package db

import (
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Dialect represents the database dialect.
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
)

// ── DB wrapper ──────────────────────────────────────────────────────────────
// DB wraps *sql.DB to auto-convert ? placeholders to $N for PostgreSQL and
// to make LastInsertId() work via RETURNING id for INSERT statements.

// DB is a dialect-aware wrapper around *sql.DB.
type DB struct {
	Raw     *sql.DB
	Dialect Dialect

	// writeMu serializes statements that may write. SQLite allows many
	// concurrent readers but only one writer, so without it a pool of
	// connections turns ordinary reads into writer-waiting too: every request
	// queued behind whichever statement held the single connection.
	writeMu         sync.Mutex
	serializeWrites bool
}

// Open opens a database connection and runs migrations.
// driver: "sqlite" or "postgres"
// dsn: connection string (file path for sqlite, URL for postgres)
// An optional maxOpen caps the connection pool; 0 keeps the per-dialect
// default. Values below 1 are treated as 1.
func Open(driver, dsn string, maxOpen ...int) (*DB, error) {
	dialect := Dialect(driver)

	limit := 0
	if len(maxOpen) > 0 {
		limit = maxOpen[0]
	}

	var raw *sql.DB
	var err error
	var serialize bool

	switch dialect {
	case DialectSQLite:
		raw, err = openSQLite(dsn, limit)
		// Only an in-file database can share one WAL between connections. An
		// in-memory database is private to each connection, so it stays pinned
		// to one, which also serializes writes on its own.
		serialize = poolSize(limit, defaultSQLitePool) > 1 && !isMemoryPath(dsn)
	case DialectPostgres:
		raw, err = openPostgres(dsn, limit)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", driver)
	}
	if err != nil {
		return nil, err
	}
	return &DB{Raw: raw, Dialect: dialect, serializeWrites: serialize}, nil
}

// Close closes the underlying database.
func (d *DB) Close() error { return d.Raw.Close() }

// Ping checks the database connection.
func (d *DB) Ping() error { return d.Raw.Ping() }

// SetMaxOpenConns sets the max open connections on the underlying DB.
// Callers that widen the SQLite pool after Open must keep write serialization
// on, otherwise two connections can attempt to write at once.
func (d *DB) SetMaxOpenConns(n int) {
	d.Raw.SetMaxOpenConns(n)
	if n > 1 {
		d.serializeWrites = true
	}
}

// SetMaxIdleConns sets the max idle connections on the underlying DB.
func (d *DB) SetMaxIdleConns(n int) { d.Raw.SetMaxIdleConns(n) }

// SetConnMaxLifetime sets the max connection lifetime on the underlying DB.
func (d *DB) SetConnMaxLifetime(t time.Duration) { d.Raw.SetConnMaxLifetime(t) }

// lockWrite takes the writer gate for statements that may modify the database.
// Exec cannot be classified reliably as a read, so all Exec and Begin calls go
// through it; SELECTs stay lock-free and run in parallel.
func (d *DB) lockWrite() {
	if d.serializeWrites {
		d.writeMu.Lock()
	}
}

func (d *DB) unlockWrite() {
	if d.serializeWrites {
		d.writeMu.Unlock()
	}
}

// Exec executes a query with automatic placeholder conversion.
// For PostgreSQL INSERT statements without RETURNING, automatically appends
// RETURNING id so that LastInsertId() works correctly.
func (d *DB) Exec(query string, args ...any) (Result, error) {
	q, a := d.convert(query, args...)
	d.lockWrite()
	defer d.unlockWrite()
	if d.Dialect == DialectPostgres && isInsert(q) && !hasReturning(q) {
		return d.execInsertReturning(q, a)
	}
	res, err := d.Raw.Exec(q, a...)
	return Result{inner: res, pg: d.Dialect == DialectPostgres}, err
}

// Query executes a query that returns rows with automatic placeholder conversion.
func (d *DB) Query(query string, args ...any) (*sql.Rows, error) {
	q, a := d.convert(query, args...)
	return d.Raw.Query(q, a...)
}

// QueryRow executes a query expected to return a single row.
func (d *DB) QueryRow(query string, args ...any) *sql.Row {
	q, a := d.convert(query, args...)
	return d.Raw.QueryRow(q, a...)
}

// Begin starts a transaction with dialect-aware SQL conversion. A transaction
// may contain writes, so it holds the writer gate until it is finished.
func (d *DB) Begin() (*Tx, error) {
	d.lockWrite()
	tx, err := d.Raw.Begin()
	if err != nil {
		d.unlockWrite()
		return nil, err
	}
	var once sync.Once
	return &Tx{inner: tx, dialect: d.Dialect, release: func() { once.Do(d.unlockWrite) }}, nil
}

// convert applies placeholder conversion for the current dialect.
func (d *DB) convert(query string, args ...any) (string, []any) {
	if d.Dialect == DialectPostgres {
		return convertPlaceholders(query), args
	}
	return query, args
}

// execInsertReturning handles INSERT ... RETURNING id for PostgreSQL.
// Only adds RETURNING id if the target table has an id column.
func (d *DB) execInsertReturning(query string, args []any) (Result, error) {
	// Check if the query targets a table without an id column
	if isTableWithoutID(query) {
		// For tables without id column, just execute without RETURNING
		res, err := d.Raw.Exec(query, args...)
		return Result{inner: res, pg: true}, err
	}
	q := strings.TrimRight(query, "; \t\n") + " RETURNING id"
	var id int64
	err := d.Raw.QueryRow(q, args...).Scan(&id)
	if err != nil {
		return Result{pg: true}, err
	}
	return Result{pg: true, lastID: id, hasID: true}, nil
}

// ── Tx wrapper ──────────────────────────────────────────────────────────────

// Tx is a dialect-aware wrapper around *sql.Tx.
type Tx struct {
	inner   *sql.Tx
	dialect Dialect
	// release hands the writer gate back exactly once, whichever of Commit or
	// Rollback runs last — deferred Rollback after Commit is the normal path.
	release func()
}

// Exec executes a query within the transaction.
func (t *Tx) Exec(query string, args ...any) (Result, error) {
	q, a := t.convert(query, args...)
	if t.dialect == DialectPostgres && isInsert(q) && !hasReturning(q) {
		return t.execInsertReturning(q, a)
	}
	res, err := t.inner.Exec(q, a...)
	return Result{inner: res, pg: t.dialect == DialectPostgres}, err
}

// Query executes a query that returns rows within the transaction.
func (t *Tx) Query(query string, args ...any) (*sql.Rows, error) {
	q, a := t.convert(query, args...)
	return t.inner.Query(q, a...)
}

// QueryRow executes a query expected to return a single row within the transaction.
func (t *Tx) QueryRow(query string, args ...any) *sql.Row {
	q, a := t.convert(query, args...)
	return t.inner.QueryRow(q, a...)
}

// Commit commits the transaction and releases the writer gate.
func (t *Tx) Commit() error {
	err := t.inner.Commit()
	t.done()
	return err
}

// Rollback aborts the transaction and releases the writer gate. Rolling back a
// finished transaction returns sql.ErrTxDone and still frees the gate.
func (t *Tx) Rollback() error {
	err := t.inner.Rollback()
	t.done()
	return err
}

func (t *Tx) done() {
	if t.release != nil {
		t.release()
	}
}

func (t *Tx) convert(query string, args ...any) (string, []any) {
	if t.dialect == DialectPostgres {
		return convertPlaceholders(query), args
	}
	return query, args
}

func (t *Tx) execInsertReturning(query string, args []any) (Result, error) {
	// Check if the query targets a table without an id column
	if isTableWithoutID(query) {
		// For tables without id column, just execute without RETURNING
		res, err := t.inner.Exec(query, args...)
		return Result{inner: res, pg: true}, err
	}
	q := strings.TrimRight(query, "; \t\n") + " RETURNING id"
	var id int64
	err := t.inner.QueryRow(q, args...).Scan(&id)
	if err != nil {
		return Result{pg: true}, err
	}
	return Result{pg: true, lastID: id, hasID: true}, nil
}

// ── Result wrapper ──────────────────────────────────────────────────────────

// Result wraps sql.Result to provide LastInsertId for PostgreSQL.
type Result struct {
	inner  sql.Result
	pg     bool
	lastID int64
	hasID  bool
}

// LastInsertId returns the auto-generated ID (works for both SQLite and PostgreSQL).
func (r Result) LastInsertId() (int64, error) {
	if r.hasID {
		return r.lastID, nil
	}
	if r.inner == nil {
		return 0, fmt.Errorf("no result")
	}
	return r.inner.LastInsertId()
}

// RowsAffected returns the number of affected rows.
func (r Result) RowsAffected() (int64, error) {
	if r.inner == nil {
		return 0, fmt.Errorf("no result")
	}
	return r.inner.RowsAffected()
}

// ── Placeholder conversion ──────────────────────────────────────────────────

var placeholderRe = regexp.MustCompile(`\?`)

// convertPlaceholders converts ? placeholders to $1, $2, … for PostgreSQL.
func convertPlaceholders(query string) string {
	n := 1
	return placeholderRe.ReplaceAllStringFunc(query, func(string) string {
		s := fmt.Sprintf("$%d", n)
		n++
		return s
	})
}

var insertRe = regexp.MustCompile(`(?i)^\s*INSERT\s+INTO\b`)

func isInsert(q string) bool { return insertRe.MatchString(q) }

func hasReturning(q string) bool {
	return strings.Contains(strings.ToUpper(q), "RETURNING")
}

// Tables that do NOT have an auto-increment integer 'id' column.
// INSERT into these tables should NOT use RETURNING id.
var tablesWithoutID = map[string]bool{
	"account_memberships":        true,
	"account_plugin_policies":    true,
	"device_attributes_reported": true,
	"device_attributes_desired":  true,
	"settings":                   true,
	"ingest_dedup":               true,
	"schema_migrations":          true,
	"oauth_states":               true,
	"external_plugins":           true, // id is TEXT (plugin name), not auto-increment
}

// isTableWithoutID checks if the INSERT query targets a table without an 'id' column.
func isTableWithoutID(query string) bool {
	upper := strings.ToUpper(query)
	for table := range tablesWithoutID {
		if strings.Contains(upper, "INTO "+strings.ToUpper(table)) {
			return true
		}
	}
	return false
}

// ── Raw open helpers (return *sql.DB for migration use) ─────────────────────

// Pool sizes used when the operator does not configure DATABASE_MAX_OPEN_CONNS.
// SQLite in WAL mode serves concurrent readers, so reads get more than one
// connection; writes are still serialized by the writer gate.
const (
	defaultSQLitePool   = 4
	defaultPostgresPool = 8
	defaultPostgresIdle = 2
	maxSQLiteIdle       = 8
)

func poolSize(configured, def int) int {
	if configured > 0 {
		return configured
	}
	return def
}

// isMemoryPath reports whether a SQLite location is an in-memory database,
// which SQLite scopes to a single connection.
func isMemoryPath(path string) bool {
	return strings.Contains(path, ":memory") || strings.Contains(path, "mode=memory")
}

func openSQLite(path string, maxOpen int) (*sql.DB, error) {
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	// synchronous(NORMAL) is the documented pairing for WAL: a commit no longer
	// fsyncs, so the writer stops spending most of its time waiting on the
	// disk. Committed transactions survive an application crash; only the last
	// ones can be lost if the whole host loses power.
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)", filepath.ToSlash(path))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	pool := poolSize(maxOpen, defaultSQLitePool)
	if isMemoryPath(path) {
		pool = 1
	}
	db.SetMaxOpenConns(pool)
	db.SetMaxIdleConns(min(pool, maxSQLiteIdle))
	db.SetConnMaxLifetime(0)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrate(db, DialectSQLite); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func openPostgres(dsn string, maxOpen int) (*sql.DB, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	pool := poolSize(maxOpen, defaultPostgresPool)
	db.SetMaxOpenConns(pool)
	db.SetMaxIdleConns(min(pool, defaultPostgresIdle))
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrate(db, DialectPostgres); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// ── Migration engine (uses raw *sql.DB, handles its own placeholders) ───────

// migrate runs all pending migrations for the given dialect.
func migrate(db *sql.DB, dialect Dialect) error {
	// Create migrations tracking table
	createMigrationsTable := `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at BIGINT NOT NULL
	)`
	if _, err := db.Exec(createMigrationsTable); err != nil {
		return err
	}

	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		var exists int
		checkQuery := `SELECT COUNT(1) FROM schema_migrations WHERE name=?`
		if dialect == DialectPostgres {
			checkQuery = `SELECT COUNT(1) FROM schema_migrations WHERE name=$1`
		}
		if err := db.QueryRow(checkQuery, name).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}

		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		raw := string(body)
		// SQLite cannot ALTER a CHECK constraint; migrations that rebuild parent
		// tables declare "PRAGMA foreign_keys=OFF" in the file. A PRAGMA executed
		// inside a transaction is a silent no-op, so the engine applies it on the
		// connection outside the tx and restores it afterwards.
		needsFKOff := strings.Contains(raw, "PRAGMA foreign_keys=OFF")
		if err := runMigration(db, dialect, name, adaptSQL(raw, dialect), needsFKOff); err != nil {
			return err
		}
	}
	return nil
}

func runMigration(db *sql.DB, dialect Dialect, name, sql string, needsFKOff bool) error {
	if needsFKOff && dialect == DialectSQLite {
		if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
			return fmt.Errorf("migration %s: disable foreign keys: %w", name, err)
		}
	}
	err := func() error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}

		insertQuery := `INSERT INTO schema_migrations(name, applied_at) VALUES(?,?)`
		if dialect == DialectPostgres {
			insertQuery = `INSERT INTO schema_migrations(name, applied_at) VALUES($1,$2)`
		}
		if _, err := tx.Exec(insertQuery, name, time.Now().UnixMilli()); err != nil {
			_ = tx.Rollback()
			return err
		}
		return tx.Commit()
	}()
	if needsFKOff && dialect == DialectSQLite {
		if _, ferr := db.Exec(`PRAGMA foreign_keys=ON`); ferr != nil && err == nil {
			return fmt.Errorf("migration %s: re-enable foreign keys: %w", name, ferr)
		}
	}
	return err
}

// adaptSQL converts migration SQL syntax for the target dialect.
// Dialect blocks (-- sqlite:begin/end, -- pg:begin/end) are resolved first.
func adaptSQL(sql string, dialect Dialect) string {
	sql = applyDirectives(sql, dialect)
	if dialect == DialectSQLite {
		return sql
	}

	result := sql

	// Remove SQLite-specific PRAGMA statements
	result = regexp.MustCompile(`(?i)PRAGMA\s+\w+\s*=\s*\w+;?`).ReplaceAllString(result, "")

	// Convert INSERT OR IGNORE INTO ... ; → INSERT INTO ... ON CONFLICT DO NOTHING;
	result = convertInsertOrIgnore(result)

	// Convert INTEGER PRIMARY KEY AUTOINCREMENT to BIGSERIAL PRIMARY KEY
	result = regexp.MustCompile(`(?i)\bINTEGER\s+PRIMARY\s+KEY\s+AUTOINCREMENT\b`).
		ReplaceAllString(result, "BIGSERIAL PRIMARY KEY")

	// Convert AUTOINCREMENT alone (for other cases)
	result = regexp.MustCompile(`(?i)\bAUTOINCREMENT\b`).ReplaceAllString(result, "")

	// Convert remaining INTEGER to BIGINT for PostgreSQL (timestamps need 64-bit)
	// This must be done after PRIMARY KEY AUTOINCREMENT conversion.
	// INTEGER PRIMARY KEY becomes BIGINT PRIMARY KEY which is valid in PostgreSQL.
	result = regexp.MustCompile(`(?i)\bINTEGER\b`).ReplaceAllString(result, "BIGINT")

	// Convert ? placeholders to $1, $2, etc.
	paramIndex := 1
	result = regexp.MustCompile(`\?`).ReplaceAllStringFunc(result, func(match string) string {
		placeholder := fmt.Sprintf("$%d", paramIndex)
		paramIndex++
		return placeholder
	})

	return result
}

// convertInsertOrIgnore converts SQLite "INSERT OR IGNORE INTO ... ;" to
// PostgreSQL "INSERT INTO ... ON CONFLICT DO NOTHING;".
func convertInsertOrIgnore(sql string) string {
	re := regexp.MustCompile(`(?i)\bINSERT\s+OR\s+IGNORE\s+INTO\b`)
	loc := re.FindAllStringIndex(sql, -1)
	if len(loc) == 0 {
		return sql
	}

	result := re.ReplaceAllString(sql, "INSERT INTO")

	for i := len(loc) - 1; i >= 0; i-- {
		start := loc[i][0]
		semiIdx := strings.Index(result[start:], ";")
		if semiIdx >= 0 {
			absIdx := start + semiIdx
			result = result[:absIdx] + " ON CONFLICT DO NOTHING" + result[absIdx:]
		} else {
			result += " ON CONFLICT DO NOTHING"
		}
	}
	return result
}

// applyDirectives keeps only the blocks marked for the dialect: lines
// between "-- sqlite:begin"/"-- sqlite:end" (or "-- pg:begin"/"-- pg:end")
// are dropped for the other dialect. Content outside any block is shared.
func applyDirectives(sql string, dialect Dialect) string {
	want := "sqlite"
	if dialect == DialectPostgres {
		want = "pg"
	}
	var b strings.Builder
	open := "" // dialect owning the current block; "" = shared
	for _, line := range strings.Split(sql, "\n") {
		switch strings.TrimSpace(line) {
		case "-- sqlite:begin":
			open = "sqlite"
			continue
		case "-- sqlite:end":
			open = ""
			continue
		case "-- pg:begin":
			open = "pg"
			continue
		case "-- pg:end":
			open = ""
			continue
		}
		if open != "" && open != want {
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

func NowMS() int64 { return time.Now().UnixMilli() }
