package services

import (
	"bytes"
	"log/slog"
	"testing"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
)

func TestRunRetentionDeletesOldRowsIncludingIngestDedup(t *testing.T) {
	cfg := config.Load()
	cfg.Platform.TelemetryRetentionDays = 7
	p := newTestPlatform(t, cfg)

	var logBuf bytes.Buffer
	p.Log = slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	prod, err := p.CreateProduct(1, ProductInput{ProductID: "ret-prod", Name: "Retention Product"})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	dev, _, err := p.CreateDevice(1, DeviceInput{ProductID: prod.ProductID, DeviceID: "dev-1", Name: "Dev 1"})
	if err != nil {
		t.Fatalf("create device: %v", err)
	}

	now := db.NowMS()
	old := now - 10*24*3600*1000
	fresh := now - 1*24*3600*1000

	// Seed one old and one fresh row in each retention-managed table.
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO telemetry_samples(device_pk, account_id, key, value_num, ts, ingested_at) VALUES(?, 1, 't', 1.0, ?, ?)`, []any{dev.ID, old, old}},
		{`INSERT INTO telemetry_samples(device_pk, account_id, key, value_num, ts, ingested_at) VALUES(?, 1, 't', 2.0, ?, ?)`, []any{dev.ID, fresh, fresh}},

		{`INSERT INTO events(device_pk, account_id, type, code, ts, ingested_at) VALUES(?, 1, 'sys', 'old', ?, ?)`, []any{dev.ID, old, old}},
		{`INSERT INTO events(device_pk, account_id, type, code, ts, ingested_at) VALUES(?, 1, 'sys', 'fresh', ?, ?)`, []any{dev.ID, fresh, fresh}},

		{`INSERT INTO device_logs(device_pk, account_id, level, message, ts, ingested_at) VALUES(?, 1, 'info', 'old', ?, ?)`, []any{dev.ID, old, old}},
		{`INSERT INTO device_logs(device_pk, account_id, level, message, ts, ingested_at) VALUES(?, 1, 'info', 'fresh', ?, ?)`, []any{dev.ID, fresh, fresh}},

		{`INSERT INTO ingest_dedup(device_pk, account_id, capability, fingerprint, seen_at) VALUES(?, 1, 'telemetry', 'fp-old', ?)`, []any{dev.ID, old}},
		{`INSERT INTO ingest_dedup(device_pk, account_id, capability, fingerprint, seen_at) VALUES(?, 1, 'telemetry', 'fp-fresh', ?)`, []any{dev.ID, fresh}},

		{`INSERT INTO attribute_history(device_pk, account_id, scope, key, value_json, updated_at) VALUES(?, 1, 'reported', 'k', '1', ?)`, []any{dev.ID, old}},
		{`INSERT INTO attribute_history(device_pk, account_id, scope, key, value_json, updated_at) VALUES(?, 1, 'reported', 'k', '2', ?)`, []any{dev.ID, fresh}},
	}
	for _, s := range stmts {
		if _, err := p.DB.Exec(s.sql, s.args...); err != nil {
			t.Fatalf("seed %s: %v", s.sql, err)
		}
	}

	p.runRetention()

	if logBuf.Len() != 0 {
		t.Fatalf("unexpected retention warnings: %s", logBuf.String())
	}

	for _, table := range []string{"telemetry_samples", "events", "device_logs", "ingest_dedup", "attribute_history"} {
		var count int
		if err := p.DB.QueryRow(`SELECT COUNT(1) FROM ` + table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 1 {
			t.Errorf("table %s: got %d rows after retention, want 1", table, count)
		}
	}
}
