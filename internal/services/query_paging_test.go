package services

import (
	"testing"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/models"
)

func TestQueryDevicesPagesAndFilters(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	tags := map[string][]string{"dev1": {"lab"}, "dev2": nil, "dev3": {"field", "lab"}}
	for _, id := range []string{"dev1", "dev2", "dev3"} {
		if _, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: id, Name: id, Tags: tags[id]}); err != nil {
			t.Fatal(err)
		}
	}

	// Paging: the total is independent of the page size.
	page, total, err := p.QueryDevices(DeviceQuery{AccountID: 1, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(page) != 2 {
		t.Fatalf("page 1: total=%d len=%d, want 3 and 2", total, len(page))
	}
	page, total, err = p.QueryDevices(DeviceQuery{AccountID: 1, Limit: 2, Offset: 2})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(page) != 1 {
		t.Fatalf("page 2: total=%d len=%d, want 3 and 1", total, len(page))
	}

	// No limit keeps the historical "everything" behaviour.
	all, total, err := p.QueryDevices(DeviceQuery{AccountID: 1})
	if err != nil || total != 3 || len(all) != 3 {
		t.Fatalf("unpaged: total=%d len=%d err=%v", total, len(all), err)
	}

	// Tag matches the exact JSON string, not a substring of another tag.
	byTag, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Tag: "lab"})
	if total != 2 || len(byTag) != 2 {
		t.Errorf("tag lab: total=%d, want 2", total)
	}
	if _, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Tag: "la"}); total != 0 {
		t.Errorf("partial tag must not match, got %d", total)
	}

	// Search treats LIKE wildcards literally.
	if _, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Search: "%"}); total != 0 {
		t.Errorf("a bare percent sign must match nothing, got %d", total)
	}
	if _, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Search: "dev2"}); total != 1 {
		t.Errorf("search dev2: total=%d, want 1", total)
	}

	// Devices never seen count as stale.
	if _, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, StaleSecs: 60}); total != 3 {
		t.Errorf("stale: total=%d, want 3 (never seen)", total)
	}

	// No live sessions in this test, so every device has transport "none".
	none, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Transport: "none", Limit: 2, Offset: 1})
	if total != 3 || len(none) != 2 {
		t.Errorf("transport none: total=%d len=%d, want 3 and 2", total, len(none))
	}
	if _, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Transport: "mqtt"}); total != 0 {
		t.Errorf("transport mqtt without sessions: total=%d, want 0", total)
	}

	// Group filter: only manual members are returned.
	gid, err := p.SaveDeviceGroup(1, 0, models.DeviceGroupInput{Name: "lab", ScopeType: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	sorted, _, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Sort: "device_id"})
	if err := p.SetDeviceGroupMembers(1, gid.ID, []int64{sorted[0].ID, sorted[2].ID}); err != nil {
		t.Fatal(err)
	}
	inGroup, total, err := p.QueryDevices(DeviceQuery{AccountID: 1, GroupID: gid.ID, Sort: "device_id", Limit: 1, Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Members sorted by device_id are sorted[0] and sorted[2]; offset 1 is the second.
	if total != 2 || len(inGroup) != 1 || inGroup[0].ID != sorted[2].ID {
		t.Errorf("group page: total=%d len=%d", total, len(inGroup))
	}
	if _, _, err := p.QueryDevices(DeviceQuery{AccountID: 2, GroupID: gid.ID}); err == nil {
		t.Error("another account must not resolve this group")
	}

	// Another account sees none of them.
	if _, total, _ := p.QueryDevices(DeviceQuery{AccountID: 2}); total != 0 {
		t.Errorf("cross-account total=%d, want 0", total)
	}
}

func TestQueryDevicesSortsInSQLAndInMemory(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"b-dev", "a-dev", "c-dev"} {
		if _, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}

	ids := func(list []models.Device) string {
		out := ""
		for _, d := range list {
			out += d.DeviceID + " "
		}
		return out
	}

	// SQL path: ascending, then descending with paging.
	asc, _, err := p.QueryDevices(DeviceQuery{AccountID: 1, Sort: "device_id"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(asc); got != "a-dev b-dev c-dev " {
		t.Errorf("asc: %q", got)
	}
	desc, total, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Sort: "device_id", Desc: true, Limit: 2})
	if total != 3 || ids(desc) != "c-dev b-dev " {
		t.Errorf("desc page: total=%d %q", total, ids(desc))
	}

	// In-memory path (transport filter) must produce the same order.
	mem, _, _ := p.QueryDevices(DeviceQuery{AccountID: 1, Transport: "none", Sort: "device_id", Desc: true, Limit: 2, Offset: 1})
	if ids(mem) != "b-dev a-dev " {
		t.Errorf("in-memory desc page: %q", ids(mem))
	}

	if ValidDeviceSort("device_id; DROP TABLE devices") {
		t.Error("arbitrary sort expression accepted")
	}
	if !ValidDeviceSort("last_seen") || !ValidDeviceSort("") {
		t.Error("supported sort keys rejected")
	}
}

func TestQueryAuditLogPagesAndSearches(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	for i := 0; i < 5; i++ {
		p.Audit(1, nil, "system", "bulk.test", "thing", "e", nil)
	}
	p.Audit(1, nil, "system", "bulk.test", "thing", "special", map[string]string{"note": "50%_off"})

	page, total, err := p.QueryAuditLog(AuditQuery{AccountID: 1, Action: "bulk.test", Limit: 2, Offset: 4})
	if err != nil {
		t.Fatal(err)
	}
	if total != 6 || len(page) != 2 {
		t.Fatalf("page: total=%d len=%d, want 6 and 2", total, len(page))
	}

	// Search is literal: "%_" must match only the row that contains it.
	hits, total, err := p.QueryAuditLog(AuditQuery{AccountID: 1, Search: "50%_"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(hits) != 1 || hits[0].EntityID != "special" {
		t.Errorf("literal search: total=%d hits=%d", total, len(hits))
	}
	if _, total, _ := p.QueryAuditLog(AuditQuery{AccountID: 1, Search: "50X"}); total != 0 {
		t.Errorf("search 50X: total=%d, want 0", total)
	}

	// Date bounds: a window in the far future matches nothing.
	if _, total, _ := p.QueryAuditLog(AuditQuery{AccountID: 1, Action: "bulk.test", From: 1 << 62}); total != 0 {
		t.Errorf("from in the future: total=%d, want 0", total)
	}

	// The legacy helper still returns a bounded list.
	legacy, err := p.ListAuditLog(1, "bulk.test", "", 3)
	if err != nil || len(legacy) != 3 {
		t.Errorf("ListAuditLog: len=%d err=%v", len(legacy), err)
	}
}
