package mcpbridge

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

func newTestPlatform(t *testing.T) (*services.Platform, int64, int64) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	database, err := db.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	now := db.NowMS()
	_, err = database.Exec(`INSERT INTO accounts(id, slug, name, status, created_at, updated_at) VALUES(1, 'main', 'Main', 'active', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert account: %v", err)
	}
	cfg := config.Config{
		DataDir:  dir,
		Database: config.DatabaseConfig{Driver: "sqlite", DSN: dbPath},
	}
	plat := services.New(database, cfg, slog.New(slog.DiscardHandler))
	prod, err := plat.CreateProduct(1, services.ProductInput{ProductID: "host", Name: "Host"})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	dev, _, err := plat.CreateDevice(1, services.DeviceInput{ProductID: prod.ProductID, DeviceID: "srv1", Name: "Server 1"})
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	if err := plat.StoreTelemetry(dev, []byte(`{"cpu":42.5,"memory":68.0}`)); err != nil {
		t.Fatalf("store telemetry: %v", err)
	}
	return plat, 1, dev.ID
}

func TestLocalDashboardCRUDAndPermissions(t *testing.T) {
	plat, accID, devID := newTestPlatform(t)
	ctx := context.Background()

	op := NewLocal(plat, models.RoleOperator, accID, "main")
	viewer := NewLocal(plat, models.RoleViewer, accID, "main")

	// Metrics discovery
	metricsAny, err := viewer.ListMonitoringMetrics(ctx, devID)
	if err != nil {
		t.Fatalf("list metrics: %v", err)
	}
	metrics := metricsAny.([]models.MonitoringMetric)
	if len(metrics) != 2 {
		t.Fatalf("want 2 metrics, got %d", len(metrics))
	}

	// Viewer cannot create
	if _, err := viewer.CreateDashboard(ctx, "Denied", nil); err == nil {
		t.Fatal("viewer must not create dashboard")
	}

	// Operator creates dashboard with normalized widgets
	widgets := normalizeWidgets([]models.MonitoringWidget{
		{Title: "CPU", Type: "gauge", Sources: []models.MetricSource{{DeviceID: devID, Key: "cpu"}}},
		{Title: "Memory", Sources: []models.MetricSource{{DeviceID: devID, Key: "memory"}}},
	})
	createdAny, err := op.CreateDashboard(ctx, "System Health", widgets)
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	created := createdAny.(*models.MonitoringDashboard)
	if created.ID <= 0 || created.Name != "System Health" || len(created.Widgets) != 2 {
		t.Fatalf("unexpected created dashboard: %+v", created)
	}
	if created.Widgets[0].Max != 100 || created.Widgets[0].Aggregation != "last" {
		t.Fatalf("gauge defaults not applied: %+v", created.Widgets[0])
	}

	// List & Get
	listAny, err := viewer.ListDashboards(ctx)
	if err != nil {
		t.Fatalf("list dashboards: %v", err)
	}
	if len(listAny.([]models.MonitoringDashboard)) != 1 {
		t.Fatalf("want 1 dashboard in list")
	}
	gotAny, err := viewer.GetDashboard(ctx, created.ID)
	if err != nil {
		t.Fatalf("get dashboard: %v", err)
	}
	if gotAny.(*models.MonitoringDashboard).Name != "System Health" {
		t.Fatalf("unexpected dashboard name")
	}

	// Update name only (version omitted, widgets omitted -> keeps widgets)
	updatedAny, err := op.UpdateDashboard(ctx, created.ID, "Host Overview", 0, nil)
	if err != nil {
		t.Fatalf("update dashboard: %v", err)
	}
	updated := updatedAny.(*models.MonitoringDashboard)
	if updated.Name != "Host Overview" || updated.Version != 2 || len(updated.Widgets) != 2 {
		t.Fatalf("unexpected updated dashboard: %+v", updated)
	}

	// Viewer cannot delete
	if err := viewer.DeleteDashboard(ctx, created.ID); err == nil {
		t.Fatal("viewer must not delete dashboard")
	}

	// Operator deletes
	if err := op.DeleteDashboard(ctx, created.ID); err != nil {
		t.Fatalf("delete dashboard: %v", err)
	}
}
