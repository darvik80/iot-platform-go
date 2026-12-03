package services

import (
	"testing"

	"cogitor-iot-platform/internal/config"
)

func TestStoreLogsRespectsCollectLogsAndDeduplicates(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	dev, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: "dev1", Name: "Dev 1"})
	if err != nil {
		t.Fatal(err)
	}
	if dev.CollectLogs {
		t.Fatal("collect_logs must be disabled by default")
	}

	payload := []byte(`{"ts":1700000000000,"level":"info","module":"wifi","message":"connected"}`)
	if err := p.StoreLogs(dev, payload); err != nil {
		t.Fatal(err)
	}
	logs, err := p.ListLogs(1, dev.ID, "", 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 0 {
		t.Fatalf("want 0 logs when collect_logs is false, got %d", len(logs))
	}

	on := true
	dev, err = p.UpdateDevice(dev.ID, DeviceInput{Name: dev.Name, Description: dev.Description, CollectLogs: &on})
	if err != nil {
		t.Fatal(err)
	}
	if !dev.CollectLogs {
		t.Fatal("collect_logs should be enabled after UpdateDevice")
	}

	if err := p.StoreLogs(dev, payload); err != nil {
		t.Fatal(err)
	}
	// Duplicate MQTT QoS 1 retransmission within 2s window must be ignored.
	if err := p.StoreLogs(dev, payload); err != nil {
		t.Fatal(err)
	}

	logs, err = p.ListLogs(1, dev.ID, "", 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 {
		t.Fatalf("want 1 log after duplicate delivery, got %d", len(logs))
	}
}
