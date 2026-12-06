package mcpbridge

import (
	"context"
	"testing"

	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

func strPtr(s string) *string { return &s }

func TestLocalDeviceAndProductManagement(t *testing.T) {
	plat, accID, devID := newTestPlatform(t)
	ctx := context.Background()

	op := NewLocal(plat, models.RoleOperator, accID, "main")
	viewer := NewLocal(plat, models.RoleViewer, accID, "main")

	// Registering every tool must not panic (schema inference for all inputs).
	if NewServer(op) == nil {
		t.Fatal("nil MCP server")
	}

	existing, err := op.device(devID)
	if err != nil {
		t.Fatalf("load device: %v", err)
	}
	hostPK := existing.ProductPK

	// Viewer cannot write anything.
	if _, err := viewer.CreateDevice(ctx, services.DeviceInput{ProductID: "host", DeviceID: "denied"}); err == nil {
		t.Error("viewer must not create device")
	}
	if _, err := viewer.UpdateDevice(ctx, devID, DeviceUpdate{Name: strPtr("x")}); err == nil {
		t.Error("viewer must not update device")
	}
	if err := viewer.SetDeviceEnabled(ctx, devID, false); err == nil {
		t.Error("viewer must not disable device")
	}
	if _, err := viewer.RotateDeviceToken(ctx, devID, false); err == nil {
		t.Error("viewer must not rotate token")
	}
	if err := viewer.DeleteDevice(ctx, devID); err == nil {
		t.Error("viewer must not delete device")
	}
	if _, err := viewer.CreateProduct(ctx, services.ProductInput{ProductID: "denied", Name: "Denied"}); err == nil {
		t.Error("viewer must not create product")
	}
	if _, err := viewer.UpdateProduct(ctx, hostPK, ProductUpdate{Name: strPtr("x")}); err == nil {
		t.Error("viewer must not update product")
	}
	if err := viewer.DeleteProduct(ctx, hostPK); err == nil {
		t.Error("viewer must not delete product")
	}

	// Operator: create device with credentials.
	createdAny, err := op.CreateDevice(ctx, services.DeviceInput{
		ProductID: "host", DeviceID: "srv2", Name: "Server 2", Tags: []string{"rack"},
	})
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	created := createdAny.(map[string]any)
	dev := created["device"].(*models.Device)
	if dev.DeviceID != "srv2" || created["credentials"] == nil {
		t.Fatalf("unexpected create result: %+v", created)
	}

	// Partial update keeps untouched fields (description and tags).
	if _, err := op.UpdateDevice(ctx, dev.ID, DeviceUpdate{Description: strPtr("rack 2")}); err != nil {
		t.Fatalf("set description: %v", err)
	}
	updAny, err := op.UpdateDevice(ctx, dev.ID, DeviceUpdate{Name: strPtr("Server Two")})
	if err != nil {
		t.Fatalf("rename device: %v", err)
	}
	upd := updAny.(*models.Device)
	if upd.Name != "Server Two" || upd.Description != "rack 2" || len(upd.Tags) != 1 || upd.Tags[0] != "rack" {
		t.Fatalf("partial update lost fields: %+v", upd)
	}

	// Enable / disable.
	if err := op.SetDeviceEnabled(ctx, dev.ID, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if cur, _ := op.device(dev.ID); cur.Enabled {
		t.Fatal("device should be disabled")
	}

	// Rotate token returns fresh credentials.
	if _, err := op.RotateDeviceToken(ctx, dev.ID, false); err != nil {
		t.Fatalf("rotate token: %v", err)
	}

	// Delete device.
	if err := op.DeleteDevice(ctx, dev.ID); err != nil {
		t.Fatalf("delete device: %v", err)
	}
	if _, err := op.device(dev.ID); err == nil {
		t.Fatal("device should be gone")
	}

	// Products: create, partial update, delete.
	prodAny, err := op.CreateProduct(ctx, services.ProductInput{ProductID: "sensor", Name: "Sensor", Description: "temp"})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	prod := prodAny.(*models.Product)
	updProdAny, err := op.UpdateProduct(ctx, prod.ID, ProductUpdate{Name: strPtr("Sensor v2")})
	if err != nil {
		t.Fatalf("update product: %v", err)
	}
	updProd := updProdAny.(*models.Product)
	if updProd.Name != "Sensor v2" || updProd.Description != "temp" {
		t.Fatalf("partial product update lost fields: %+v", updProd)
	}
	if err := op.DeleteProduct(ctx, prod.ID); err != nil {
		t.Fatalf("delete product: %v", err)
	}

	// Product with devices cannot be deleted.
	if err := op.DeleteProduct(ctx, hostPK); err == nil {
		t.Fatal("product with devices must not be deleted")
	}
}

func TestLocalDeviceManagementIsAccountScoped(t *testing.T) {
	plat, _, devID := newTestPlatform(t)
	ctx := context.Background()

	now := db.NowMS()
	if _, err := plat.DB.Exec(`INSERT INTO accounts(id, slug, name, status, created_at, updated_at) VALUES(2, 'other', 'Other', 'active', ?, ?)`, now, now); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	other := NewLocal(plat, models.RoleAdmin, 2, "other")

	if _, err := other.UpdateDevice(ctx, devID, DeviceUpdate{Name: strPtr("hijack")}); err == nil {
		t.Error("foreign device must not be updated")
	}
	if err := other.SetDeviceEnabled(ctx, devID, false); err == nil {
		t.Error("foreign device must not be disabled")
	}
	if _, err := other.RotateDeviceToken(ctx, devID, false); err == nil {
		t.Error("foreign device token must not be rotated")
	}
	if err := other.DeleteDevice(ctx, devID); err == nil {
		t.Error("foreign device must not be deleted")
	}

	cur, err := plat.DB.Query(`SELECT COUNT(1) FROM devices WHERE id=? AND name='Server 1'`, devID)
	if err != nil {
		t.Fatalf("verify device: %v", err)
	}
	defer cur.Close()
	var n int
	if cur.Next() {
		_ = cur.Scan(&n)
	}
	if n != 1 {
		t.Fatal("foreign writes modified the device")
	}
}
