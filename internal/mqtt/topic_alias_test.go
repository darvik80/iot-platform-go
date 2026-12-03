package mqtt

import (
	"bytes"
	"io"
	"math"
	"net"
	"testing"
	"time"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"

	"cogitor-iot-platform/internal/protocol"
	"cogitor-iot-platform/internal/services"
)

const aliasTestTopic = "platform/v1/up/cam/edge01/telemetry"

func TestTopicAliasLimit(t *testing.T) {
	cases := []struct{ in, want int }{
		{-5, 0}, {0, 0}, {1, 1}, {10, 10}, {math.MaxUint16, math.MaxUint16},
		{math.MaxUint16 + 1, math.MaxUint16}, {math.MaxInt, math.MaxUint16},
	}
	for _, c := range cases {
		if got := topicAliasLimit(c.in); got != uint16(c.want) {
			t.Errorf("topicAliasLimit(%d)=%d want %d", c.in, got, c.want)
		}
	}
}

// newAliasHook builds the hook with an explicit alias ceiling, bypassing config.
func newAliasHook(t *testing.T, max int) *platHook {
	t.Helper()
	b, _, _, _ := newIsolationBroker(t)
	b.aliasMax = topicAliasLimit(max)
	return &platHook{b: b}
}

// aliasClient builds a connected MQTT 5 client: serverMax sizes the inbound
// table, clientMax is what the client declared for our outbound table.
func aliasClient(user string, serverMax, clientMax uint16) *mochi.Client {
	cl := &mochi.Client{
		ID:  "alias-session",
		Net: mochi.ClientConnection{Remote: "127.0.0.1:41234"},
		Properties: mochi.ClientProperties{
			ProtocolVersion: 5,
			Username:        []byte(user),
			Props:           packets.Properties{TopicAliasMaximum: clientMax},
		},
		State: mochi.ClientState{TopicAliases: mochi.NewTopicAliases(serverMax)},
	}
	// ParseConnect resizes the outbound table to the client's declaration.
	cl.State.TopicAliases.Outbound = mochi.NewOutboundTopicAliases(clientMax)
	return cl
}

func publishPacket(topic string, alias uint16) packets.Packet {
	return packets.Packet{
		FixedHeader:     packets.FixedHeader{Type: packets.Publish},
		TopicName:       topic,
		ProtocolVersion: 5,
		Properties:      packets.Properties{TopicAlias: alias, TopicAliasFlag: alias > 0},
	}
}

func TestInboundAliasRegistersThenReuses(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("cam.edge01", 10, 0)

	registered, err := h.OnPacketRead(cl, publishPacket(aliasTestTopic, 3))
	if err != nil {
		t.Fatalf("registration publish rejected: %v", err)
	}
	if registered.TopicName != aliasTestTopic {
		t.Fatalf("registration topic changed to %q", registered.TopicName)
	}
	if registered.Properties.TopicAliasFlag {
		t.Fatal("alias flag should be cleared once the name is resolved")
	}

	reused, err := h.OnPacketRead(cl, publishPacket("", 3))
	if err != nil {
		t.Fatalf("alias-only publish rejected: %v", err)
	}
	if reused.TopicName != aliasTestTopic {
		t.Fatalf("alias-only publish resolved to %q want %q", reused.TopicName, aliasTestTopic)
	}
	if reused.Properties.TopicAlias != 0 || reused.Properties.TopicAliasFlag {
		t.Fatalf("alias properties survived resolution: %+v", reused.Properties)
	}
}

func TestInboundAliasReregistration(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("cam.edge01", 10, 0)

	const other = "platform/v1/up/cam/edge01/event"
	if _, err := h.OnPacketRead(cl, publishPacket(aliasTestTopic, 1)); err != nil {
		t.Fatal(err)
	}
	second, err := h.OnPacketRead(cl, publishPacket(other, 1))
	if err != nil {
		t.Fatal(err)
	}
	if second.TopicName != other {
		t.Fatalf("re-registering alias kept %q want %q", second.TopicName, other)
	}
	after, err := h.OnPacketRead(cl, publishPacket("", 1))
	if err != nil {
		t.Fatal(err)
	}
	if after.TopicName != other {
		t.Fatalf("alias now resolves to %q want %q", after.TopicName, other)
	}
}

func TestInboundAliasUnknownIsProtocolViolation(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("cam.edge01", 10, 0)

	_, err := h.OnPacketRead(cl, publishPacket("", 7))
	if err == nil {
		t.Fatal("alias never registered on this connection must not be accepted")
	}
	if code, ok := err.(packets.Code); !ok || code.Code != packets.ErrProtocolViolation.Code {
		t.Fatalf("err=%v want protocol violation 0x82", err)
	}
}

func TestInboundAliasZeroLeftToLibrary(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("cam.edge01", 10, 0)

	out, err := h.OnPacketRead(cl, publishPacket(aliasTestTopic, 0))
	if err != nil {
		t.Fatalf("alias 0 must not be judged here: %v", err)
	}
	if out.TopicName != aliasTestTopic || out.Properties.TopicAliasFlag {
		t.Fatalf("packet rewritten: %+v", out)
	}
}

func TestInboundAliasBeyondCeilingLeftToLibrary(t *testing.T) {
	h := newAliasHook(t, 3)
	cl := aliasClient("cam.edge01", 10, 0)

	out, err := h.OnPacketRead(cl, publishPacket("", 4))
	if err != nil {
		t.Fatalf("over-ceiling alias must not be judged here: %v", err)
	}
	if out.Properties.TopicAlias != 4 || !out.Properties.TopicAliasFlag {
		t.Fatalf("over-ceiling alias was consumed: %+v", out.Properties)
	}

	if _, err := h.OnPacketRead(cl, publishPacket(aliasTestTopic, 3)); err != nil {
		t.Fatal(err)
	}
	resolved, err := h.OnPacketRead(cl, publishPacket("", 3))
	if err != nil || resolved.TopicName != aliasTestTopic {
		t.Fatalf("alias %d resolved to %q err=%v", 3, resolved.TopicName, err)
	}
}

func TestInboundAliasIgnoredWhenDisabled(t *testing.T) {
	h := newAliasHook(t, 0)
	cl := aliasClient("cam.edge01", 10, 0)

	if _, err := h.OnPacketRead(cl, publishPacket(aliasTestTopic, 1)); err != nil {
		t.Fatal(err)
	}
	out, err := h.OnPacketRead(cl, publishPacket("", 1))
	if err != nil {
		t.Fatalf("disabled aliasing must not disconnect: %v", err)
	}
	if out.TopicName != "" || !out.Properties.TopicAliasFlag {
		t.Fatalf("disabled aliasing rewrote the packet: %+v", out.Properties)
	}
}

func TestInboundAliasIgnoresOtherPacketTypes(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("cam.edge01", 10, 0)

	sub := packets.Packet{
		FixedHeader: packets.FixedHeader{Type: packets.Subscribe},
		Properties:  packets.Properties{TopicAlias: 1, TopicAliasFlag: true},
	}
	out, err := h.OnPacketRead(cl, sub)
	if err != nil || out.Properties.TopicAlias != 1 {
		t.Fatalf("subscribe rewritten: %+v err=%v", out.Properties, err)
	}
}

func TestConnackAdvertisesAliasMaximum(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("cam.edge01", 10, 0)

	connack := packets.Packet{
		FixedHeader:     packets.FixedHeader{Type: packets.Connack},
		ProtocolVersion: 5,
	}
	got := h.OnPacketEncode(cl, connack)
	if got.Properties.TopicAliasMaximum != 10 {
		t.Fatalf("CONNACK advertised %d want 10", got.Properties.TopicAliasMaximum)
	}
}

func TestConnackAdvertiseSkipped(t *testing.T) {
	cl := aliasClient("cam.edge01", 10, 0)

	t.Run("rejected connect", func(t *testing.T) {
		h := newAliasHook(t, 10)
		pk := packets.Packet{
			FixedHeader:     packets.FixedHeader{Type: packets.Connack},
			ProtocolVersion: 5,
			ReasonCode:      packets.ErrBadUsernameOrPassword.Code,
		}
		if got := h.OnPacketEncode(cl, pk); got.Properties.TopicAliasMaximum != 0 {
			t.Fatalf("failure CONNACK advertised %d", got.Properties.TopicAliasMaximum)
		}
	})

	t.Run("mqtt 3.1.1", func(t *testing.T) {
		h := newAliasHook(t, 10)
		pk := packets.Packet{FixedHeader: packets.FixedHeader{Type: packets.Connack}, ProtocolVersion: 4}
		if got := h.OnPacketEncode(cl, pk); got.Properties.TopicAliasMaximum != 0 {
			t.Fatalf("v311 CONNACK advertised %d", got.Properties.TopicAliasMaximum)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		h := newAliasHook(t, 0)
		pk := packets.Packet{FixedHeader: packets.FixedHeader{Type: packets.Connack}, ProtocolVersion: 5}
		if got := h.OnPacketEncode(cl, pk); got.Properties.TopicAliasMaximum != 0 {
			t.Fatalf("disabled broker advertised %d", got.Properties.TopicAliasMaximum)
		}
	})
}

func TestOutboundAliasOnDirectPublish(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("", 10, 10)

	const other = "platform/v1/commands/cam/edge01/rpc"

	first := h.OnPacketEncode(cl, publishPacket(aliasTestTopic, 0))
	if !first.Properties.TopicAliasFlag || first.Properties.TopicAlias != 1 {
		t.Fatalf("first publish got alias %+v want 1", first.Properties)
	}
	if first.TopicName != aliasTestTopic {
		t.Fatalf("registration publish must keep the name, got %q", first.TopicName)
	}

	again := h.OnPacketEncode(cl, publishPacket(aliasTestTopic, 0))
	if again.Properties.TopicAlias != 1 || again.TopicName != "" {
		t.Fatalf("repeat publish: alias=%d topic=%q want 1 and empty", again.Properties.TopicAlias, again.TopicName)
	}

	second := h.OnPacketEncode(cl, publishPacket(other, 0))
	if second.Properties.TopicAlias != 2 || second.TopicName != other {
		t.Fatalf("new topic: alias=%d topic=%q want 2 and the name", second.Properties.TopicAlias, second.TopicName)
	}
}

func TestOutboundAliasLeftAlone(t *testing.T) {
	h := newAliasHook(t, 10)

	t.Run("already aliased by the server", func(t *testing.T) {
		cl := aliasClient("", 10, 10)
		pk := publishPacket(aliasTestTopic, 4)
		if got := h.OnPacketEncode(cl, pk); got.Properties.TopicAlias != 4 || got.TopicName != aliasTestTopic {
			t.Fatalf("server-aliased packet rewritten: %+v", got)
		}
	})

	t.Run("client declined aliases", func(t *testing.T) {
		cl := aliasClient("", 10, 0)
		pk := publishPacket(aliasTestTopic, 0)
		got := h.OnPacketEncode(cl, pk)
		if got.Properties.TopicAliasFlag || got.TopicName != aliasTestTopic {
			t.Fatalf("zero-capacity client got %+v topic=%q", got.Properties, got.TopicName)
		}
	})

	t.Run("mqtt 3.1.1", func(t *testing.T) {
		cl := aliasClient("", 10, 10)
		pk := publishPacket(aliasTestTopic, 0)
		pk.ProtocolVersion = 4
		if got := h.OnPacketEncode(cl, pk); got.Properties.TopicAliasFlag {
			t.Fatal("v311 publish carries a v5 property")
		}
	})

	t.Run("disabled", func(t *testing.T) {
		off := newAliasHook(t, 0)
		cl := aliasClient("", 10, 10)
		if got := off.OnPacketEncode(cl, publishPacket(aliasTestTopic, 0)); got.Properties.TopicAliasFlag {
			t.Fatal("disabled broker aliased an outbound publish")
		}
	})
}

func TestOutboundAliasTableBoundedByClient(t *testing.T) {
	h := newAliasHook(t, 10)
	cl := aliasClient("", 10, 2)

	for i, want := range []uint16{1, 2, 0} {
		pk := h.OnPacketEncode(cl, publishPacket(aliasTestTopic+string(rune('a'+i)), 0))
		if pk.Properties.TopicAlias != want {
			t.Fatalf("publish %d alias=%d want %d", i, pk.Properties.TopicAlias, want)
		}
		if want == 0 && (pk.Properties.TopicAliasFlag || pk.TopicName == "") {
			t.Fatalf("overflow publish was still modified: %+v", pk)
		}
	}
}

// readPacket returns the type and the body after the fixed header of one packet.
func readPacket(r io.Reader) (byte, []byte, error) {
	head := make([]byte, 1)
	if _, err := io.ReadFull(r, head); err != nil {
		return 0, nil, err
	}
	remaining, shift := 0, 0
	for {
		b := make([]byte, 1)
		if _, err := io.ReadFull(r, b); err != nil {
			return 0, nil, err
		}
		remaining += int(b[0]&0x7f) << shift
		shift += 7
		if b[0]&0x80 == 0 {
			break
		}
		if shift > 21 {
			return 0, nil, io.ErrUnexpectedEOF
		}
	}
	body := make([]byte, remaining)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return head[0] >> 4, body, nil
}

// TestWireTopicAlias drives a real connection, because both halves of the
// bridge depend on where mochi calls the hooks: CONNACK has to offer aliases
// and an alias-only PUBLISH has to survive ACL and reach ingest.
func TestWireTopicAlias(t *testing.T) {
	b, plat, alice, _ := newIngestBroker(t)
	b.cfg.MQTT.Addr = "127.0.0.1:0"
	b.aliasMax = 10
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	// Ingest runs on its own goroutine per publish; give it time to hand the
	// database back before the test closes it.
	defer time.Sleep(300 * time.Millisecond)
	defer b.Close()

	creds, err := plat.RotateDeviceToken(alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", b.listenAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	connect := packets.Packet{
		FixedHeader:     packets.FixedHeader{Type: packets.Connect},
		ProtocolVersion: 5,
		Connect: packets.ConnectParams{
			ProtocolName:     []byte("MQTT"),
			ClientIdentifier: "alias-wire",
			Clean:            true,
			Keepalive:        60,
			Username:         []byte(alice.ProductID + "." + alice.DeviceID),
			Password:         []byte(creds.AccessToken),
			UsernameFlag:     true,
			PasswordFlag:     true,
		},
		Properties: packets.Properties{TopicAliasMaximum: 10},
	}
	var buf bytes.Buffer
	if err := connect.ConnectEncode(&buf); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(buf.Bytes()); err != nil {
		t.Fatal(err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, body, err := readPacket(conn)
	if err != nil {
		t.Fatalf("no CONNACK: %v", err)
	}
	if kind != byte(packets.Connack) {
		t.Fatalf("first packet type %d, want connack", kind)
	}
	var ack packets.Packet
	ack.FixedHeader = packets.FixedHeader{Type: packets.Connack}
	ack.ProtocolVersion = 5
	if err := ack.ConnackDecode(body); err != nil {
		t.Fatalf("connack decode: %v", err)
	}
	if ack.ReasonCode != 0 {
		t.Fatalf("connect refused with 0x%02x", ack.ReasonCode)
	}
	if ack.Properties.TopicAliasMaximum != 10 {
		t.Fatalf("CONNACK topic alias maximum = %d, want 10", ack.Properties.TopicAliasMaximum)
	}

	up := protocol.FullUpRoot(alice.ProductID, alice.DeviceID) + protocol.UpTelemetry
	send := func(topic string, alias uint16, payload string) {
		t.Helper()
		pk := packets.Packet{
			FixedHeader:     packets.FixedHeader{Type: packets.Publish},
			ProtocolVersion: 5,
			TopicName:       topic,
			Payload:         []byte(payload),
			Properties:      packets.Properties{TopicAlias: alias, TopicAliasFlag: alias > 0},
		}
		var out bytes.Buffer
		if err := pk.PublishEncode(&out); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(out.Bytes()); err != nil {
			t.Fatal(err)
		}
	}

	send(up, 1, `{"a":1}`) // registers the alias
	send("", 1, `{"b":2}`) // alias alone, which is what the feature is for
	waitForTelemetry(t, plat, alice.ID, "a", "b")

	send("", 7, `{"c":3}`) // an alias this connection never registered
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if kind, _, err := readPacket(conn); err == nil && kind != byte(packets.Disconnect) {
		t.Fatalf("unregistered alias answered with packet type %d", kind)
	}
	time.Sleep(200 * time.Millisecond)
	samples, err := plat.QueryTelemetry(alice.ID, nil, 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range samples {
		if s.Key == "c" {
			t.Fatal("telemetry from an unregistered alias was ingested")
		}
	}
}

func waitForTelemetry(t *testing.T, plat *services.Platform, devicePK int64, keys ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		samples, err := plat.QueryTelemetry(devicePK, nil, 0, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		seen, missing := map[string]bool{}, false
		for _, s := range samples {
			seen[s.Key] = true
		}
		for _, k := range keys {
			if !seen[k] {
				missing = true
			}
		}
		if !missing {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("telemetry keys %v never arrived, have %+v", keys, samples)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
