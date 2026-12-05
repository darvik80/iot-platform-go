package services

import (
	"fmt"
	"testing"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/models"
)

func TestDeviceTagsIndexAndScopeCaps(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "fleet", Name: "Fleet"})
	if err != nil {
		t.Fatal(err)
	}

	const n = 40
	for i := 0; i < n; i++ {
		tags := []string{"bench"}
		if i%2 == 0 {
			tags = append(tags, "even")
		}
		if _, _, err := p.CreateDevice(1, DeviceInput{
			ProductID: prod.ProductID,
			DeviceID:  fmt.Sprintf("d-%02d", i),
			Tags:      tags,
		}); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	var indexed int
	if err := p.DB.QueryRow(`SELECT COUNT(*) FROM device_tags WHERE account_id=1 AND tag='bench'`).Scan(&indexed); err != nil {
		t.Fatal(err)
	}
	if indexed != n {
		t.Fatalf("device_tags bench count=%d, want %d", indexed, n)
	}

	page, total, err := p.QueryDevices(DeviceQuery{AccountID: 1, Tag: "even", Limit: 5, Offset: 0, Sort: "device_id"})
	if err != nil {
		t.Fatal(err)
	}
	if total != n/2 || len(page) != 5 {
		t.Fatalf("tag page total=%d len=%d, want total=%d len=5", total, len(page), n/2)
	}

	ids, err := p.ResolveScopeCapped(1, models.Scope{Type: models.ScopeTag, Tag: "bench"}, maxScopeDevices)
	if err != nil {
		t.Fatalf("ResolveScopeCapped within limit: %v", err)
	}
	if len(ids) != n {
		t.Fatalf("ResolveScopeCapped len=%d, want %d", len(ids), n)
	}

	if _, err := p.ResolveScopeCapped(1, models.Scope{Type: models.ScopeTag, Tag: "bench"}, 10); err == nil {
		t.Fatal("expected overflow error for tight scope cap")
	}

	if _, err := p.ResolveScopeCapped(1, models.Scope{Type: models.ScopeTag, Tag: "bench"}, monitorMaxScopeDevices); err == nil {
		t.Fatal("widget scope cap should reject 40-device tag")
	}

	// Updating tags must keep the index in sync (drop old, add new).
	dev, err := p.GetDevice(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpdateDevice(dev.ID, DeviceInput{Tags: []string{"reindexed"}}); err != nil {
		t.Fatal(err)
	}
	var stillBench, nowReindexed int
	_ = p.DB.QueryRow(`SELECT COUNT(*) FROM device_tags WHERE device_id=? AND tag='bench'`, dev.ID).Scan(&stillBench)
	_ = p.DB.QueryRow(`SELECT COUNT(*) FROM device_tags WHERE device_id=? AND tag='reindexed'`, dev.ID).Scan(&nowReindexed)
	if stillBench != 0 || nowReindexed != 1 {
		t.Fatalf("tag sync after update: bench=%d reindexed=%d", stillBench, nowReindexed)
	}
}

func TestNormalizeTagsBounds(t *testing.T) {
	long := make([]byte, maxTagLen+10)
	for i := range long {
		long[i] = 'a'
	}
	in := []string{"  a ", "a", "", string(long), "b"}
	for i := 0; i < maxDeviceTags+5; i++ {
		in = append(in, fmt.Sprintf("t%d", i))
	}
	out := normalizeTags(in)
	if len(out) != maxDeviceTags {
		t.Fatalf("len=%d, want %d", len(out), maxDeviceTags)
	}
	if out[0] != "a" || len(out[1]) != maxTagLen {
		t.Fatalf("unexpected normalize result: %#v", out[:3])
	}
}
