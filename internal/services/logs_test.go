package services

import (
	"testing"

	"cogitor-iot-platform/internal/config"
)

// Device logs are always stored; collect_logs (desired logsEnabled) only tells the
// device whether to send them, so the platform never drops what the device sends.
func TestStoreLogsAlwaysStoresAndDeduplicates(t *testing.T) {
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
		t.Fatal("logsEnabled must default to false")
	}

	payload := []byte(`{"ts":1700000000000,"level":"info","module":"wifi","message":"connected"}`)
	if err := p.StoreLogs(dev, payload); err != nil {
		t.Fatal(err)
	}
	// Duplicate MQTT QoS 1 retransmission within 2s window (explicit ts) must be ignored.
	if err := p.StoreLogs(dev, payload); err != nil {
		t.Fatal(err)
	}

	logs, err := p.ListLogs(1, dev.ID, "", 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 {
		t.Fatalf("want 1 log after duplicate delivery, got %d", len(logs))
	}
}

// Lines without an explicit ts are distinct even when identical in a short window.
func TestStoreLogsKeepsRepeatedLinesWithoutTS(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	dev, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: "dev2", Name: "Dev 2"})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"level":"info","module":"wifi","message":"retry"}`)
	for i := 0; i < 3; i++ {
		if err := p.StoreLogs(dev, payload); err != nil {
			t.Fatal(err)
		}
	}
	logs, err := p.ListLogs(1, dev.ID, "", 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 3 {
		t.Fatalf("want 3 log lines without ts, got %d", len(logs))
	}
}
