package services

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
)

// newTestPlatform creates a Platform with a fresh SQLite database,
// runs migrations, and inserts a default account (id=1) so that
// foreign key constraints on products.account_id are satisfied.
// testDir creates a temporary directory removed at the end of the test.
// Windows can keep SQLite's WAL/SHM files locked for a moment after Close, so
// removal is retried briefly instead of failing the test on a transient lock.
// Call it before opening the database: cleanups run in reverse order, so the
// directory is removed after the database is closed.
func testDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "iot-services-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 40; i++ {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Logf("temp dir %s could not be removed (still locked)", dir)
	})
	return dir
}

func newTestPlatform(t *testing.T, cfg config.Config) *Platform {
	t.Helper()
	dir := testDir(t)
	dbPath := filepath.Join(dir, "test.db")
	database, err := db.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// db.Open already runs migrations, so tables are created

	// Insert default account so FK constraints are satisfied
	_, err = database.Exec(`INSERT INTO accounts(id, slug, name, status, created_at, updated_at) VALUES(1, 'default', 'Default Account', 'active', ?, ?)`,
		db.NowMS(), db.NowMS())
	if err != nil {
		t.Fatalf("insert default account: %v", err)
	}

	if cfg.DataDir == "" {
		cfg.DataDir = dir
	}
	if cfg.Database.Driver == "" {
		cfg.Database.Driver = "sqlite"
		cfg.Database.DSN = dbPath
	}

	log := slog.New(slog.DiscardHandler)
	return New(database, cfg, log)
}
