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

// Device clocks may be uptime-relative: newest rows must still come first.
func TestListLogsNewestFirstByInsertOrder(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	dev, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: "dev3", Name: "Dev 3"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.StoreLogs(dev, []byte(`{"ts":1700000000000,"level":"info","message":"epoch"}`)); err != nil {
		t.Fatal(err)
	}
	if err := p.StoreLogs(dev, []byte(`{"ts":4200,"level":"info","message":"uptime"}`)); err != nil {
		t.Fatal(err)
	}
	logs, err := p.ListLogs(1, dev.ID, "", 0, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 || logs[0].Message != "uptime" {
		t.Fatalf("newest insert must come first, got %+v", logs)
	}
	if logs[0].TS < 1577836800000 {
		t.Fatalf("unsynced uptime ts must be normalized to server time, got %d", logs[0].TS)
	}
}

func TestNormalizeLogTS(t *testing.T) {
	now := int64(1796270000000)
	if got := normalizeLogTS(0, now); got != now {
		t.Errorf("ts=0: got %d, want %d", got, now)
	}
	if got := normalizeLogTS(4200, now); got != now {
		t.Errorf("uptime ts=4200: got %d, want %d", got, now)
	}
	if got := normalizeLogTS(1700000000, now); got != 1700000000000 {
		t.Errorf("seconds ts: got %d, want 1700000000000", got)
	}
	if got := normalizeLogTS(1700000000123, now); got != 1700000000123 {
		t.Errorf("ms ts: got %d, want 1700000000123", got)
	}
}
