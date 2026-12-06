package services

import (
	"strconv"
	"testing"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/models"
)

// Product and tag groups must resolve their members (previously they errored
// with "invalid product_id"/"invalid tag") and stay inside the account.
func TestGroupMembersForProductAndTagScopes(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, tc := range []struct {
		id   string
		tags []string
	}{
		{"a", []string{"outdoor"}},
		{"b", []string{"indoor", "outdoor"}},
		{"c", []string{"indoor"}},
	} {
		d, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: tc.id, Name: tc.id, Tags: tc.tags})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}

	// Foreign account product must not leak devices.
	if _, err := p.DB.Exec(`INSERT INTO accounts(id, slug, name, status, created_at, updated_at) VALUES(2, 'other', 'Other', 'active', ?, ?)`, db.NowMS(), db.NowMS()); err != nil {
		t.Fatal(err)
	}
	other, err := p.CreateProduct(2, ProductInput{ProductID: "other", Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.CreateDevice(2, DeviceInput{ProductID: other.ProductID, DeviceID: "x", Name: "x", Tags: []string{"outdoor"}}); err != nil {
		t.Fatal(err)
	}

	prodGroup, err := p.SaveDeviceGroup(1, 0, models.DeviceGroupInput{Name: "All esp", ScopeType: "product", ScopeFilter: `{"product_id":` + strconv.FormatInt(prod.ID, 10) + `}`})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.GetDeviceGroupMembers(1, prodGroup.ID)
	if err != nil {
		t.Fatalf("product group members: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("product group members = %v, want 3 devices", got)
	}

	tagGroup, err := p.SaveDeviceGroup(1, 0, models.DeviceGroupInput{Name: "Outdoor", ScopeType: "tag", ScopeFilter: `{"tag":"outdoor"}`})
	if err != nil {
		t.Fatal(err)
	}
	got, err = p.GetDeviceGroupMembers(1, tagGroup.ID)
	if err != nil {
		t.Fatalf("tag group members: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("tag group members = %v, want 2 devices", got)
	}

	// Another account asking for the same group id sees nothing.
	if _, err := p.GetDeviceGroupMembers(2, tagGroup.ID); err == nil {
		t.Error("foreign account should not read group members")
	}
}
