package mcpbridge

import (
	"context"
	"testing"

	"cogitor-iot-platform/internal/auth"
	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

// fakeCoAPSink stands in for the CoAP server: it reports a fixed status.
type fakeCoAPSink struct{ st models.CoAPStatus }

func (f *fakeCoAPSink) DeliverDownlink(*models.Device, string, string, []byte) bool { return false }
func (f *fakeCoAPSink) DropDevice(int64)                                            {}
func (f *fakeCoAPSink) Status() models.CoAPStatus                                   { return f.st }

// fakeOpsPub accepts every publish so OTA cancel can reach the downlink path.
type fakeOpsPub struct{}

func (fakeOpsPub) Publish(string, byte, bool, []byte) error          { return nil }
func (fakeOpsPub) Connected() bool                                   { return true }
func (fakeOpsPub) PublishToUser(string, string, byte, []byte) error  { return nil }
func (fakeOpsPub) PublishToDevice(int64, string, byte, []byte) error { return nil }

func TestCoAPStatusAndConnectionAreAccountScoped(t *testing.T) {
	plat, accID, devID := newTestPlatform(t)
	ctx := context.Background()
	foreignAcc := accID + 1
	plat.CoAP = &fakeCoAPSink{st: models.CoAPStatus{
		Listening: true,
		Clients: []models.CoAPClient{
			{DevicePK: devID, AccountID: accID, DeviceID: "srv1", Remote: "10.0.0.5:5683"},
			{DevicePK: 999, AccountID: foreignAcc, DeviceID: "foreign", Remote: "10.9.9.9:5683"},
		},
		Events: []models.CoAPEvent{
			{AccountID: accID, Level: "info", Kind: "connect", Device: "srv1"},
			{AccountID: foreignAcc, Level: "info", Kind: "connect", Device: "foreign"},
		},
	}}

	op := NewLocal(plat, models.RoleOperator, accID, "main")
	out, err := op.CoAPStatus(ctx)
	if err != nil {
		t.Fatalf("coap status: %v", err)
	}
	st := out.(models.CoAPStatus)
	if !st.Listening || len(st.Clients) != 1 || st.Clients[0].DevicePK != devID {
		t.Fatalf("own account should see only its CoAP client, got %+v", st.Clients)
	}
	if len(st.Events) != 1 || st.ClientCount != 1 {
		t.Fatalf("own account should see only its CoAP events/count, got events=%d count=%d", len(st.Events), st.ClientCount)
	}

	// The device detail reports the live CoAP session in the connection block.
	detail, err := op.GetDevice(ctx, devID)
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	conn := detail.(map[string]any)["connection"].(map[string]any)
	sess, ok := conn["coap_session"].(*models.CoAPClient)
	if !ok || sess == nil || sess.Remote != "10.0.0.5:5683" {
		t.Fatalf("connection.coap_session missing or wrong: %#v", conn["coap_session"])
	}
	if _, ok := conn["coap_port"]; !ok {
		t.Error("connection.coap_port missing")
	}
	if _, ok := conn["note"].(string); !ok {
		t.Error("connection.note missing")
	}

	// Another account cannot read the device, and sees none of its sessions.
	other := NewLocal(plat, models.RoleOperator, foreignAcc, "other")
	if _, err := other.GetDevice(ctx, devID); err == nil {
		t.Error("foreign account must not read device")
	}
	otherOut, _ := other.CoAPStatus(ctx)
	for _, c := range otherOut.(models.CoAPStatus).Clients {
		if c.DevicePK == devID {
			t.Error("foreign account must not see the device's CoAP session")
		}
	}
}

func TestDTLSCredentialsOnlyOnCreateAndRotate(t *testing.T) {
	plat, accID, _ := newTestPlatform(t)
	ctx := context.Background()
	plat.Cfg.CoAP = config.CoAPConfig{Enabled: true, Addr: ":5683", DTLSAddr: ":5684"}
	op := NewLocal(plat, models.RoleOperator, accID, "main")

	createdAny, err := op.CreateDevice(ctx, services.DeviceInput{ProductID: "host", DeviceID: "dtls1"})
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	created := createdAny.(map[string]any)
	dev := created["device"].(*models.Device)
	creds := created["credentials"].(*models.DeviceCredentials)
	if creds.DTLS == nil {
		t.Fatal("create must return the dtls block when CoAP is enabled")
	}
	if creds.DTLS.Identity != "host.dtls1" {
		t.Errorf("identity = %q, want host.dtls1", creds.DTLS.Identity)
	}
	// The PSK is the SHA-256 the server stores as access_token_hash.
	if creds.DTLS.PSK != auth.HashToken(creds.AccessToken) {
		t.Error("PSK must equal HashToken(access token)")
	}
	if creds.DTLS.DTLSPort != 5684 || creds.DTLS.UDPPort != 5683 {
		t.Errorf("ports = udp %d dtls %d", creds.DTLS.UDPPort, creds.DTLS.DTLSPort)
	}
	if creds.DTLS.URI != "coaps://"+creds.BrokerHost+":5684" {
		t.Errorf("uri = %q", creds.DTLS.URI)
	}

	rotAny, err := op.RotateDeviceToken(ctx, dev.ID, false)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	rotated := rotAny.(*models.DeviceCredentials)
	if rotated.DTLS == nil || rotated.DTLS.PSK != auth.HashToken(rotated.AccessToken) || rotated.DTLS.PSK == creds.DTLS.PSK {
		t.Fatal("rotate must return a fresh PSK matching the new token")
	}

	// Plain device reads never expose the key.
	detail, err := op.GetDevice(ctx, dev.ID)
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if _, leaked := detail.(map[string]any)["dtls"]; leaked {
		t.Error("device detail must not carry dtls credentials")
	}

	// With CoAP disabled there is no DTLS identity to hand out.
	plat.Cfg.CoAP.Enabled = false
	createdAny, err = op.CreateDevice(ctx, services.DeviceInput{ProductID: "host", DeviceID: "dtls2"})
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	if createdAny.(map[string]any)["credentials"].(*models.DeviceCredentials).DTLS != nil {
		t.Error("dtls block must be omitted when CoAP is disabled")
	}
}

func TestListEventsAndLogsAreScoped(t *testing.T) {
	plat, accID, devID := newTestPlatform(t)
	ctx := context.Background()
	dev, err := plat.GetDevice(devID)
	if err != nil {
		t.Fatal(err)
	}
	if err := plat.RecordEvent(dev, "", "ops", "warning", "TEST_OPS", "hello from test", 0, nil); err != nil {
		t.Fatalf("record event: %v", err)
	}
	if err := plat.StoreLogs(dev, []byte(`{"level":"warn","message":"retry-now"}`)); err != nil {
		t.Fatalf("store logs: %v", err)
	}

	viewer := NewLocal(plat, models.RoleViewer, accID, "main")
	evAny, err := viewer.ListEvents(ctx, devID, "", 10)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	found := false
	for _, e := range evAny.([]models.Event) {
		if e.Code == "TEST_OPS" {
			found = true
		}
	}
	if !found {
		t.Error("device events must include the recorded event")
	}

	logAny, err := viewer.ListLogs(ctx, devID, "", 10)
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	logs := logAny.([]models.DeviceLog)
	if len(logs) != 1 || logs[0].Message != "retry-now" {
		t.Fatalf("device logs = %+v", logs)
	}

	// Account-wide listing (devicePK 0) works for the owner...
	allAny, err := viewer.ListEvents(ctx, 0, "", 10)
	if err != nil || len(allAny.([]models.Event)) == 0 {
		t.Fatalf("account-wide events: %v", err)
	}
	// ...and another account sees nothing, and cannot address the device.
	other := NewLocal(plat, models.RoleViewer, accID+1, "other")
	otherAny, err := other.ListEvents(ctx, 0, "", 10)
	if err != nil || len(otherAny.([]models.Event)) != 0 {
		t.Errorf("foreign account must see no events, got %d (err %v)", len(otherAny.([]models.Event)), err)
	}
	if _, err := other.ListEvents(ctx, devID, "", 10); err == nil {
		t.Error("foreign account must not list events of the device")
	}
	if _, err := other.ListLogs(ctx, devID, "", 10); err == nil {
		t.Error("foreign account must not list logs of the device")
	}
}

func TestOTAToolsRespectRolesAndAccount(t *testing.T) {
	plat, accID, devID := newTestPlatform(t)
	plat.SetPublisher(fakeOpsPub{})
	ctx := context.Background()

	fw, err := plat.RegisterFirmware(accID, services.FirmwareInput{
		ProductID: "host", Version: "1.0.0", Size: 4,
		SHA256: "00", URL: "https://example.com/fw.bin",
	})
	if err != nil {
		t.Fatalf("register firmware: %v", err)
	}

	viewer := NewLocal(plat, models.RoleViewer, accID, "main")
	op := NewLocal(plat, models.RoleOperator, accID, "main")

	fwAny, err := viewer.ListFirmware(ctx, "host")
	if err != nil || len(fwAny.([]models.OTAFirmware)) != 1 {
		t.Fatalf("viewer list firmware: %v", err)
	}

	// Viewers may read jobs but never start or cancel them.
	if _, err := viewer.StartOTA(ctx, devID, fw.ID, false); err == nil {
		t.Error("viewer must not start OTA")
	}
	if err := viewer.CancelOTA(ctx, devID, "", ""); err == nil {
		t.Error("viewer must not cancel OTA")
	}

	// Operators start a job for an own device; the device is offline, so it stays pending.
	jobAny, err := op.StartOTA(ctx, devID, fw.ID, false)
	if err != nil {
		t.Fatalf("operator start OTA: %v", err)
	}
	if job := jobAny.(*models.OTAJob); job.FirmwareID != fw.ID {
		t.Errorf("job firmware = %d, want %d", job.FirmwareID, fw.ID)
	}
	jobsAny, err := viewer.ListOTAJobs(ctx, 0)
	if err != nil || len(jobsAny.([]models.OTAJob)) != 1 {
		t.Fatalf("list OTA jobs: %v", err)
	}

	// A foreign account can neither start a job on the device nor use its firmware.
	foreign := NewLocal(plat, models.RoleOperator, accID+1, "other")
	if _, err := foreign.StartOTA(ctx, devID, fw.ID, false); err == nil {
		t.Error("foreign account must not start OTA on the device")
	}
	if _, err := op.StartOTA(ctx, devID, 987654, false); err == nil {
		t.Error("unknown firmware must be rejected")
	}

	if err := op.CancelOTA(ctx, devID, "", "test cancel"); err != nil {
		t.Fatalf("operator cancel OTA: %v", err)
	}
}
