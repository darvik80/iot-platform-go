package coap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	piondtls "github.com/pion/dtls/v3"
	"github.com/plgd-dev/go-coap/v3/dtls"
	"github.com/plgd-dev/go-coap/v3/message"
	"github.com/plgd-dev/go-coap/v3/message/codes"
	"github.com/plgd-dev/go-coap/v3/message/pool"
	"github.com/plgd-dev/go-coap/v3/udp"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

func setupTestCoAP(t *testing.T) (*services.Platform, *Server, *models.Device, string) {
	t.Helper()
	database, err := db.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	if _, err := database.Exec(`INSERT INTO accounts(id, slug, name, status, created_at, updated_at) VALUES(1, 'default', 'Default', 'active', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	plat := services.New(database, config.Config{}, nil)
	if err := plat.ReloadDeviceMaps(); err != nil {
		t.Fatal(err)
	}
	if _, err := plat.CreateProduct(1, services.ProductInput{ProductID: "sensor", Name: "Sensor"}); err != nil {
		t.Fatal(err)
	}
	dev, creds, err := plat.CreateDevice(1, services.DeviceInput{ProductID: "sensor", DeviceID: "coap1", Name: "CoAP 1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := plat.ReloadDeviceMaps(); err != nil {
		t.Fatal(err)
	}

	srv := New(config.CoAPConfig{
		Enabled:     true,
		Addr:        "127.0.0.1:0",
		DTLSAddr:    "127.0.0.1:0",
		IdleTimeout: 60 * time.Second,
	}, plat, nil)
	plat.CoAP = srv
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)

	return plat, srv, dev, creds.AccessToken
}

func TestCoAPUDPTelemetryAuthAndCBOR(t *testing.T) {
	plat, srv, dev, token := setupTestCoAP(t)

	cc, err := udp.Dial(srv.UDPAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Unauthorized without token
	resp, err := cc.Post(ctx, "/v1/t", message.AppJSON, bytes.NewReader([]byte(`{"temp":21.5}`)))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code() != codes.Unauthorized {
		t.Fatalf("expected 4.01 Unauthorized, got %v", resp.Code())
	}

	// 2. JSON telemetry with ?token=
	resp, err = cc.Post(ctx, "/v1/t", message.AppJSON, bytes.NewReader([]byte(`{"temp":22.5}`)), message.Option{ID: message.URIQuery, Value: []byte("token=" + token)})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code() != codes.Changed {
		t.Fatalf("expected 2.04 Changed, got %v", resp.Code())
	}

	// 3. CBOR telemetry
	cborPayload, err := cbor.Marshal(map[string]any{"hum": 55.0})
	if err != nil {
		t.Fatal(err)
	}
	resp, err = cc.Post(ctx, "/v1/t", message.AppCBOR, bytes.NewReader(cborPayload), message.Option{ID: message.URIQuery, Value: []byte("token=" + token)})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code() != codes.Changed {
		t.Fatalf("expected 2.04 Changed for CBOR, got %v", resp.Code())
	}

	latest, err := plat.LatestTelemetry(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest["temp"].ValueNum == nil || *latest["temp"].ValueNum != 22.5 {
		t.Fatalf("expected temp=22.5, got %+v", latest["temp"])
	}
	if latest["hum"].ValueNum == nil || *latest["hum"].ValueNum != 55.0 {
		t.Fatalf("expected hum=55.0, got %+v", latest["hum"])
	}

	// 4. NTP with CBOR Accept
	resp, err = cc.Get(ctx, "/v1/ntp",
		message.Option{ID: message.URIQuery, Value: []byte("token=" + token)},
		message.Option{ID: message.Accept, Value: []byte{byte(message.AppCBOR)}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code() != codes.Content {
		t.Fatalf("expected 2.05 Content for NTP, got %v", resp.Code())
	}
	body, _ := io.ReadAll(resp.Body())
	var ntpResp map[string]any
	if err := cbor.Unmarshal(body, &ntpResp); err != nil {
		t.Fatalf("expected valid CBOR NTP response: %v", err)
	}
	if ntpResp["serverRecvTime"] == nil || ntpResp["serverSendTime"] == nil {
		t.Fatalf("missing NTP fields: %+v", ntpResp)
	}
}

func TestCoAPPollingAndRPCRoundTrip(t *testing.T) {
	plat, srv, dev, token := setupTestCoAP(t)

	cc, err := udp.Dial(srv.UDPAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Touch device so CoAP knows it's a CoAP device
	_, err = cc.Post(ctx, "/v1/s", message.AppJSON, bytes.NewReader([]byte(`{"online":true}`)), message.Option{ID: message.URIQuery, Value: []byte("token=" + token)})
	if err != nil {
		t.Fatal(err)
	}

	// Invoke RPC in background; device polls GET /v1/r/cmd and replies POST /v1/r/res
	rpcDone := make(chan models.RPCCall, 1)
	rpcErr := make(chan error, 1)
	go func() {
		call, err := plat.InvokeRPC(ctx, dev, services.RPCRequest{Method: "ping", Params: map[string]any{"x": 1}, TimeoutMS: 3000}, true)
		if err != nil {
			rpcErr <- err
			return
		}
		rpcDone <- *call
	}()

	var cmdBody []byte
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := cc.Get(ctx, "/v1/r/cmd", message.Option{ID: message.URIQuery, Value: []byte("token=" + token)})
		if err != nil {
			t.Fatal(err)
		}
		if resp.Code() == codes.Content {
			cmdBody, _ = io.ReadAll(resp.Body())
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(cmdBody) == 0 {
		t.Fatal("did not receive queued RPC command via polling GET /v1/r/cmd")
	}

	var cmd struct {
		ID     int64  `json:"id"`
		Method string `json:"method"`
	}
	if err := json.Unmarshal(cmdBody, &cmd); err != nil || cmd.ID == 0 || cmd.Method != "ping" {
		t.Fatalf("unexpected rpc cmd: %s", string(cmdBody))
	}

	reply, _ := json.Marshal(map[string]any{"id": cmd.ID, "code": 0, "result": map[string]any{"pong": true}})
	resp, err := cc.Post(ctx, "/v1/r/res", message.AppJSON, bytes.NewReader(reply), message.Option{ID: message.URIQuery, Value: []byte("token=" + token)})
	if err != nil || resp.Code() != codes.Changed {
		t.Fatalf("rpc reply failed: err=%v resp=%v", err, resp)
	}

	select {
	case err := <-rpcErr:
		t.Fatalf("InvokeRPC failed: %v", err)
	case call := <-rpcDone:
		if call.Status != "ok" {
			t.Fatalf("expected rpc status ok, got %+v", call)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for InvokeRPC")
	}
}

func TestCoAPObserveDesiredAttributes(t *testing.T) {
	plat, srv, dev, token := setupTestCoAP(t)

	cc, err := udp.Dial(srv.UDPAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	got := make(chan []byte, 4)
	obs, err := cc.Observe(ctx, "/v1/a/upd", func(req *pool.Message) {
		b, _ := io.ReadAll(req.Body())
		got <- b
	}, message.Option{ID: message.URIQuery, Value: []byte("token=" + token)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = obs.Cancel(ctx) }()

	// Drain initial observe response ("{}")
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial observe response")
	}

	// Update desired attribute -> should push via Observe
	if err := plat.SetDesired(dev, map[string]any{"interval": 30}, true); err != nil {
		t.Fatal(err)
	}

	select {
	case b := <-got:
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil || m["interval"] != float64(30) {
			t.Fatalf("unexpected observe payload: %s", string(b))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for observe notification")
	}
}

func TestCoAPDTLSPSK(t *testing.T) {
	plat, srv, dev, _ := setupTestCoAP(t)

	dtlsCfg := &piondtls.Config{
		PSK: func(hint []byte) ([]byte, error) {
			return []byte(dev.AccessTokenHash), nil
		},
		PSKIdentityHint: []byte(dev.ProductID + "." + dev.DeviceID),
		CipherSuites: []piondtls.CipherSuiteID{
			piondtls.TLS_PSK_WITH_AES_128_CCM_8,
			piondtls.TLS_PSK_WITH_AES_128_GCM_SHA256,
		},
	}

	cc, err := dtls.Dial(srv.DTLSAddr(), dtlsCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// No ?token= needed — authenticated via DTLS PSK identity!
	resp, err := cc.Post(ctx, "/v1/e", message.AppJSON, bytes.NewReader([]byte(`{"type":"boot","severity":"info","code":"BOOT","message":"dtls ok"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code() != codes.Changed {
		t.Fatalf("expected 2.04 Changed over DTLS, got %v", resp.Code())
	}

	events, err := plat.ListEvents(1, dev.ID, "", 0, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	foundBoot := false
	for _, ev := range events {
		if ev.Code == "BOOT" {
			foundBoot = true
			break
		}
	}
	if !foundBoot {
		t.Fatalf("expected BOOT event, got %+v", events)
	}
}
