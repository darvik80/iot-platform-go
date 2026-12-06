package services

import (
	"testing"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/models"
)

func TestResolveScopeTagExactAndAccountScoped(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	prod, err := p.CreateProduct(1, ProductInput{ProductID: "esp", Name: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	outdoor, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: "a", Tags: []string{"outdoor"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: "b", Tags: []string{"indoor"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := p.DB.Exec(`INSERT INTO accounts(id, slug, name, status, created_at, updated_at) VALUES(2, 'other', 'Other', 'active', ?, ?)`, db.NowMS(), db.NowMS()); err != nil {
		t.Fatal(err)
	}
	other, err := p.CreateProduct(2, ProductInput{ProductID: "other", Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.CreateDevice(2, DeviceInput{ProductID: other.ProductID, DeviceID: "x", Tags: []string{"outdoor"}}); err != nil {
		t.Fatal(err)
	}

	ids, err := p.ResolveScope(1, models.Scope{Type: models.ScopeTag, Tag: "outdoor"})
	if err != nil {
		t.Fatalf("ResolveScope tag: %v", err)
	}
	if len(ids) != 1 || ids[0] != outdoor.ID {
		t.Fatalf("ResolveScope(tag=outdoor) = %v, want only account-1 device %d", ids, outdoor.ID)
	}

	ids, err = p.ResolveScope(1, models.Scope{Type: models.ScopeTag, Tag: "out"})
	if err != nil {
		t.Fatalf("ResolveScope substring: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("ResolveScope(tag=out) = %v, want empty (exact match only)", ids)
	}

	tagGroup, err := p.SaveDeviceGroup(1, 0, models.DeviceGroupInput{Name: "Outdoor", ScopeType: "tag", ScopeFilter: `{"tag":"outdoor"}`})
	if err != nil {
		t.Fatal(err)
	}
	ids, err = p.ResolveScope(1, models.Scope{Type: models.ScopeGroup, GroupID: tagGroup.ID})
	if err != nil {
		t.Fatalf("ResolveScope group: %v", err)
	}
	if len(ids) != 1 || ids[0] != outdoor.ID {
		t.Fatalf("ResolveScope(group=tag) = %v, want [%d]", ids, outdoor.ID)
	}
}
