package db

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// testDir creates a temporary directory removed at the end of the test.
// Windows can keep SQLite's WAL/SHM files locked for a moment after Close, so
// removal is retried briefly instead of failing the test on a transient lock.
func testDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "iot-db-test-")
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

func TestPoolSize(t *testing.T) {
	for _, tc := range []struct {
		name       string
		configured int
		def        int
		want       int
	}{
		{"unset keeps default", 0, defaultSQLitePool, defaultSQLitePool},
		{"negative falls back", -5, defaultSQLitePool, defaultSQLitePool},
		{"explicit wins", 12, defaultSQLitePool, 12},
		{"one is honored", 1, defaultPostgresPool, 1},
	} {
		if got := poolSize(tc.configured, tc.def); got != tc.want {
			t.Errorf("%s: poolSize(%d, %d) = %d, want %d", tc.name, tc.configured, tc.def, got, tc.want)
		}
	}
}

func TestIsMemoryPath(t *testing.T) {
	cases := map[string]bool{
		":memory:":                          true,
		":memory":                           true,
		"file:mem?mode=memory&cache=shared": true,
		"/opt/iot-platform/lib/platform.db": false,
		"./data/platform.db":                false,
		"/srv/memory.db":                    false,
	}
	for path, want := range cases {
		if got := isMemoryPath(path); got != want {
			t.Errorf("isMemoryPath(%q) = %v, want %v", path, got, want)
		}
	}
}

// An in-memory SQLite database is private to each connection, so widening the
// pool would hand different callers different (empty) databases.
func TestOpenMemoryDatabaseKeepsSingleConnection(t *testing.T) {
	d, err := Open("sqlite", ":memory:", 8)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if got := d.Raw.Stats().MaxOpenConnections; got != 1 {
		t.Errorf("max open connections = %d, want 1 for an in-memory database", got)
	}
	if d.serializeWrites {
		t.Error("write gate on for a single connection: the pool already serializes")
	}
}

func TestOpenFileDatabasePoolAndGate(t *testing.T) {
	t.Run("default pool serializes writes", func(t *testing.T) {
		d, err := Open("sqlite", filepath.Join(testDir(t), "default.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if got, want := d.Raw.Stats().MaxOpenConnections, defaultSQLitePool; got != want {
			t.Errorf("max open connections = %d, want %d", got, want)
		}
		if !d.serializeWrites {
			t.Error("write gate off with a multi-connection SQLite pool")
		}
	})

	t.Run("configured pool is applied", func(t *testing.T) {
		d, err := Open("sqlite", filepath.Join(testDir(t), "custom.db"), 3)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if got := d.Raw.Stats().MaxOpenConnections; got != 3 {
			t.Errorf("max open connections = %d, want 3", got)
		}
	})

	t.Run("single connection needs no gate", func(t *testing.T) {
		d, err := Open("sqlite", filepath.Join(testDir(t), "one.db"), 1)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if d.serializeWrites {
			t.Error("write gate on for a one-connection pool")
		}
	})
}

func TestSQLiteWALPragmas(t *testing.T) {
	d, err := Open("sqlite", filepath.Join(testDir(t), "pragma.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var mode string
	if err := d.Raw.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %q, want wal", mode)
	}
	// 1 = NORMAL: committed work survives an application crash without an fsync
	// per commit, which is what made the writer crawl on slow cloud disks.
	var sync int
	if err := d.Raw.QueryRow(`PRAGMA synchronous`).Scan(&sync); err != nil {
		t.Fatal(err)
	}
	if sync != 1 {
		t.Errorf("synchronous = %d, want 1 (NORMAL)", sync)
	}
}

// The incident this guards: one SQLite connection shared by reads, writes,
// telemetry ingest and the alert evaluator. A caller holding it for a second
// stalled every other request, and the dashboard retried into a queue of
// minutes. Reads must not wait for an open write transaction.
func TestSQLiteReadDoesNotWaitForOpenTransaction(t *testing.T) {
	d, err := Open("sqlite", filepath.Join(testDir(t), "concurrency.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE samples (id INTEGER PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO samples(value) VALUES ('committed')`); err != nil {
		t.Fatal(err)
	}

	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`INSERT INTO samples(value) VALUES ('uncommitted')`); err != nil {
		t.Fatal(err)
	}

	reads := make(chan int, 1)
	go func() {
		var n int
		if err := d.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n); err != nil {
			reads <- -1
			return
		}
		reads <- n
	}()

	var n int
	select {
	case n = <-reads:
	case <-time.After(5 * time.Second):
		t.Fatal("read blocked behind an open write transaction")
	}
	if n == -1 {
		t.Fatal("read while a writer is open returned an error")
	}
	// The writer is still open, so its row is invisible — but the read ran.
	if n != 1 {
		t.Errorf("read saw %d rows while the writer held one uncommitted row, want 1", n)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("after commit read saw %d rows, want 2", n)
	}
}

func TestConcurrentWritesAllLand(t *testing.T) {
	d, err := Open("sqlite", filepath.Join(testDir(t), "writers.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE jobs (id INTEGER PRIMARY KEY, owner TEXT)`); err != nil {
		t.Fatal(err)
	}

	const writers = 12
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := d.Exec(`INSERT INTO jobs(owner) VALUES(?)`, "w"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent write failed: %v", err)
	}

	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != writers {
		t.Errorf("rows = %d, want %d", n, writers)
	}
}

// A transaction releases the writer gate exactly once even though the deferred
// Rollback runs after Commit, which is the pattern used across the services.
func TestTxReleasesWriterGateOnce(t *testing.T) {
	d, err := Open("sqlite", filepath.Join(testDir(t), "gate.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err == nil {
		t.Error("rollback after commit reported success")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := d.Exec(`CREATE TABLE after_gate (id INTEGER PRIMARY KEY)`); err != nil {
			t.Errorf("write after committed transaction failed: %v", err)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("writer gate was not released by Commit")
	}
}
