package coap

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/plgd-dev/go-coap/v3/message"
	"github.com/plgd-dev/go-coap/v3/message/codes"
	"github.com/plgd-dev/go-coap/v3/net/blockwise"
	"github.com/plgd-dev/go-coap/v3/options"
	"github.com/plgd-dev/go-coap/v3/udp"
)

// These tests cover RFC 7959 block-wise transfer end to end over UDP. go-coap's
// server layer assembles Block1 uploads and slices Block2 responses itself, so the
// platform handlers see whole bodies. The client below keeps its own block-wise
// layer off, so the blocks on the wire are exactly the ones the test builds.

// blockValue encodes a Block1/Block2 option value: NUM | M | SZX.
func blockValue(num uint32, more bool, szx uint8) uint32 {
	v := num << 4
	if more {
		v |= 1 << 3
	}
	return v | uint32(szx&0x7)
}

// uintOption encodes a CoAP uint option in its minimal big-endian form.
func uintOption(id message.OptionID, v uint32) message.Option {
	var b []byte
	switch {
	case v == 0:
		b = nil
	case v <= 0xFF:
		b = []byte{byte(v)}
	case v <= 0xFFFF:
		b = []byte{byte(v >> 8), byte(v)}
	default:
		b = []byte{byte(v >> 16), byte(v >> 8), byte(v)}
	}
	return message.Option{ID: id, Value: b}
}

// TestCoAPBlock1UplinkIsReassembled sends an attribute report of 700 bytes in
// 256-byte blocks, as STM32 firmware does. Intermediate blocks get 2.31 Continue,
// and the last block is stored as one report.
func TestCoAPBlock1UplinkIsReassembled(t *testing.T) {
	plat, srv, dev, token := setupTestCoAP(t)
	cc, err := udp.Dial(srv.UDPAddr(), options.WithBlockwise(false, blockwise.SZX256, time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	body := []byte(`{"blob":"` + strings.Repeat("x", 700) + `"}`)
	query := message.Option{ID: message.URIQuery, Value: []byte("token=" + token)}
	const szx, size = 4, 256
	for num := 0; num*size < len(body); num++ {
		start := num * size
		end := start + size
		more := true
		if end >= len(body) {
			end = len(body)
			more = false
		}
		resp, err := cc.Post(ctx, "/v1/a", message.AppJSON, bytes.NewReader(body[start:end]),
			query, uintOption(message.Block1, blockValue(uint32(num), more, szx)))
		if err != nil {
			t.Fatalf("block %d: %v", num, err)
		}
		want := codes.Continue
		if !more {
			want = codes.Changed
		}
		if resp.Code() != want {
			t.Fatalf("block %d: code %v, want %v", num, resp.Code(), want)
		}
	}

	reported, _, err := plat.GetAttributes(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if blob, _ := reported["blob"].(string); len(blob) != 700 {
		t.Fatalf("reported blob = %d bytes, want 700", len(blob))
	}
}

// TestCoAPBlock2DownlinkIsSliced reads a desired-attribute body of about 1.5 KB
// in 256-byte blocks, the way the device fetches it.
func TestCoAPBlock2DownlinkIsSliced(t *testing.T) {
	plat, srv, dev, token := setupTestCoAP(t)
	if err := plat.SetDesired(dev, map[string]any{"big": strings.Repeat("y", 1500)}, false); err != nil {
		t.Fatal(err)
	}
	cc, err := udp.Dial(srv.UDPAddr(), options.WithBlockwise(false, blockwise.SZX256, time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	query := message.Option{ID: message.URIQuery, Value: []byte("token=" + token)}
	var assembled []byte
	for num := uint32(0); ; num++ {
		resp, err := cc.Get(ctx, "/v1/a", query, uintOption(message.Block2, blockValue(num, false, 4)))
		if err != nil {
			t.Fatalf("block %d: %v", num, err)
		}
		if resp.Code() != codes.Content {
			t.Fatalf("block %d: code %v", num, resp.Code())
		}
		v, err := resp.Options().GetUint32(message.Block2)
		if err != nil {
			t.Fatalf("block %d: no Block2 option", num)
		}
		if got := v >> 4; got != num || v&0x7 != 4 {
			t.Fatalf("block %d: Block2 value %d", num, v)
		}
		payload, err := resp.ReadBody()
		if err != nil {
			t.Fatal(err)
		}
		assembled = append(assembled, payload...)
		if v&(1<<3) == 0 {
			break
		}
	}

	var got map[string]string
	if err := json.Unmarshal(assembled, &got); err != nil {
		t.Fatalf("assembled body is not JSON: %v", err)
	}
	if len(got["big"]) != 1500 {
		t.Fatalf("desired big = %d bytes, want 1500", len(got["big"]))
	}
}
