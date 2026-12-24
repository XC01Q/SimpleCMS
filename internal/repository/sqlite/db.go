package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/simplecms/simplecms/internal/database"
	_ "modernc.org/sqlite"
)

// DB wraps a database connection pool configured for WAL mode and foreign keys on SQLite,
// while supporting alternate engines via OpenWithConfig.
type DB struct {
	sql         *sql.DB
	db          *database.DB
	dbPath      string
	engine      database.Engine
	dialect     database.Dialect
	schemaEpoch atomic.Int64
}

// SchemaEpoch returns a monotonically increasing counter bumped whenever migrations change schema.
func (d *DB) SchemaEpoch() int64 {
	if d == nil {
		return 0
	}
	return d.schemaEpoch.Load()
}

// BumpSchemaEpoch invalidates cached schema introspection state across repositories.
func (d *DB) BumpSchemaEpoch() {
	if d != nil {
		d.schemaEpoch.Add(1)
	}
}

// Open initializes a SQLite database at dbPath (or ":memory:") with WAL and foreign keys.
func Open(ctx context.Context, dbPath string) (*DB, error) {
	return OpenWithConfig(ctx, database.Config{
		Engine: database.EngineSQLite,
		Path:   dbPath,
	})
}

// OpenWithConfig opens a database connection pool using internal/database configuration.
// It preserves SQLite behavior for EngineSQLite and attaches dialect metadata for all engines.
func OpenWithConfig(ctx context.Context, cfg database.Config) (*DB, error) {
	if cfg.Engine == "" {
		cfg.Engine = database.EngineSQLite
	}
	engine := database.NormalizeEngine(string(cfg.Engine))
	if engine == database.EngineSQLite {
		dbPath := cfg.Path
		isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
		if !isMemory {
			dir := filepath.Dir(dbPath)
			if dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o750); err != nil {
					return nil, fmt.Errorf("create db directory %q: %w", dir, err)
				}
			}
		}

		dsn := buildDSN(dbPath, isMemory)
		sqlDB, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
		}

		if isMemory {
			sqlDB.SetMaxOpenConns(1)
			sqlDB.SetMaxIdleConns(1)
		} else {
			maxOpen := cfg.MaxOpenConns
			if maxOpen <= 0 {
				maxOpen = 4
			}
			maxIdle := cfg.MaxIdleConns
			if maxIdle <= 0 {
				maxIdle = 4
			}
			sqlDB.SetMaxOpenConns(maxOpen)
			sqlDB.SetMaxIdleConns(maxIdle)
		}
		if cfg.ConnMaxLifetime > 0 {
			sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
		}

		if err := sqlDB.PingContext(ctx); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("ping sqlite: %w", err)
		}

		// Ensure pragmas are active on the connection.
		if _, err := sqlDB.ExecContext(ctx, "PRAGMA foreign_keys = ON;"); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("enable foreign_keys: %w", err)
		}
		if !isMemory {
			if _, err := sqlDB.ExecContext(ctx, "PRAGMA journal_mode = WAL;"); err != nil {
				_ = sqlDB.Close()
				return nil, fmt.Errorf("enable WAL mode: %w", err)
			}
		}

		return &DB{
			sql:     sqlDB,
			dbPath:  dbPath,
			engine:  database.EngineSQLite,
			dialect: database.DialectFor(database.EngineSQLite),
		}, nil
	}

	wrapped, err := database.Open(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &DB{
		sql:     wrapped.SQL(),
		db:      wrapped,
		engine:  wrapped.Engine(),
		dialect: wrapped.Dialect(),
	}, nil
}

// Engine returns the active database engine.
func (d *DB) Engine() database.Engine {
	if d == nil || d.engine == "" {
		return database.EngineSQLite
	}
	return d.engine
}

// Dialect returns the active SQL dialect helper.
func (d *DB) Dialect() database.Dialect {
	if d == nil || d.dialect == nil {
		return database.DialectFor(database.EngineSQLite)
	}
	return d.dialect
}

// Database returns the underlying *database.DB when opened via OpenWithConfig for a non-SQLite engine.
func (d *DB) Database() *database.DB {
	if d == nil {
		return nil
	}
	return d.db
}

func buildDSN(dbPath string, isMemory bool) string {
	params := url.Values{}
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_pragma", "temp_store(MEMORY)")
	params.Add("_pragma", "cache_size(-16000)")
	if !isMemory {
		params.Add("_pragma", "journal_mode(WAL)")
		params.Add("_pragma", "journal_size_limit(67108864)")
	}
	params.Add("_time_format", "sqlite")

	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	return dbPath + sep + params.Encode()
}

// SQL returns the underlying *sql.DB handle.
func (d *DB) SQL() *sql.DB {
	return d.sql
}

// Close closes the database connection pool.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

// Ping verifies database connectivity.
func (d *DB) Ping(ctx context.Context) error {
	return d.sql.PingContext(ctx)
}

var reSafeTableIdent = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Tx wraps *sql.Tx with dialect-aware query rebinding and portable helpers.
type Tx struct {
	tx      *sql.Tx
	dialect database.Dialect
	engine  database.Engine
}

// SQL returns the underlying *sql.Tx handle.
func (t *Tx) SQL() *sql.Tx {
	return t.tx
}

// ExecContext executes a statement after rebinding positional placeholders for the active dialect.
func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, t.dialect.Rebind(query), args...)
}

// QueryContext executes a query after rebinding positional placeholders for the active dialect.
func (t *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, t.dialect.Rebind(query), args...)
}

// QueryRowContext executes a single-row query after rebinding positional placeholders for the active dialect.
func (t *Tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, t.dialect.Rebind(query), args...)
}

// InsertReturningID inserts a row and returns its generated integer ID across SQLite, PostgreSQL, and MySQL.
func (t *Tx) InsertReturningID(ctx context.Context, query string, args ...any) (int64, error) {
	return insertReturningID(ctx, t.tx, t.dialect, query, args...)
}

// TableExists reports whether the named table exists in the current schema/database.
func (t *Tx) TableExists(ctx context.Context, name string) (bool, error) {
	return tableExists(ctx, t.tx, t.dialect, name)
}

// Commit commits the transaction.
func (t *Tx) Commit() error {
	return t.tx.Commit()
}

// Rollback aborts the transaction.
func (t *Tx) Rollback() error {
	return t.tx.Rollback()
}

// ExecContext executes a statement after rebinding positional placeholders for the active dialect.
func (d *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.sql.ExecContext(ctx, d.Dialect().Rebind(query), args...)
}

// QueryContext executes a query after rebinding positional placeholders for the active dialect.
func (d *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.sql.QueryContext(ctx, d.Dialect().Rebind(query), args...)
}

// QueryRowContext executes a single-row query after rebinding positional placeholders for the active dialect.
func (d *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return d.sql.QueryRowContext(ctx, d.Dialect().Rebind(query), args...)
}

// BeginTx starts a dialect-aware transaction wrapping *sql.Tx.
func (d *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	tx, err := d.sql.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{
		tx:      tx,
		dialect: d.Dialect(),
		engine:  d.Engine(),
	}, nil
}

// InsertReturningID inserts a row and returns its generated integer ID across SQLite, PostgreSQL, and MySQL.
func (d *DB) InsertReturningID(ctx context.Context, query string, args ...any) (int64, error) {
	return insertReturningID(ctx, d.sql, d.Dialect(), query, args...)
}

// TableExists reports whether the named table exists in the current schema/database.
func (d *DB) TableExists(ctx context.Context, name string) (bool, error) {
	return tableExists(ctx, d.sql, d.Dialect(), name)
}

// TableColumns returns the column names of tableName using engine-appropriate metadata queries.
func (d *DB) TableColumns(ctx context.Context, tableName string) ([]string, error) {
	tableName = strings.TrimSpace(tableName)
	if !reSafeTableIdent.MatchString(tableName) {
		return nil, fmt.Errorf("invalid table identifier %q", tableName)
	}
	switch d.Engine() {
	case database.EnginePostgres:
		rows, err := d.sql.QueryContext(ctx,
			"SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 ORDER BY ordinal_position",
			tableName,
		)
		if err != nil {
			return nil, fmt.Errorf("list columns for %s: %w", tableName, err)
		}
		defer rows.Close()
		return scanColumnNames(rows)
	case database.EngineMySQL:
		rows, err := d.sql.QueryContext(ctx,
			"SELECT column_name FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? ORDER BY ordinal_position",
			tableName,
		)
		if err != nil {
			return nil, fmt.Errorf("list columns for %s: %w", tableName, err)
		}
		defer rows.Close()
		return scanColumnNames(rows)
	default:
		// tableName is validated against ^[A-Za-z0-9_]+$ above.
		pragma := fmt.Sprintf(`PRAGMA table_info("%s");`, tableName) // #nosec G201 -- validated identifier
		rows, err := d.sql.QueryContext(ctx, pragma)
		if err != nil {
			return nil, fmt.Errorf("pragma table_info(%s): %w", tableName, err)
		}
		defer rows.Close()
		var cols []string
		for rows.Next() {
			var (
				cid     int
				name    string
				colType string
				notNull int
				dfltVal any
				pk      int
			)
			if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltVal, &pk); err != nil {
				return nil, fmt.Errorf("scan table_info: %w", err)
			}
			cols = append(cols, name)
		}
		return cols, rows.Err()
	}
}

func scanColumnNames(rows *sql.Rows) ([]string, error) {
	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan column name: %w", err)
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

// FormatTime formats a timestamp for parameter binding in the active dialect.
func (d *DB) FormatTime(t time.Time) any {
	return d.Dialect().FormatTime(t)
}

// FormatNullTime formats a nullable timestamp for parameter binding in the active dialect.
func (d *DB) FormatNullTime(t *time.Time) any {
	return d.Dialect().FormatNullTime(t)
}

type sqlExecQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type sqlRowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func insertReturningID(ctx context.Context, exec sqlExecQuerier, dialect database.Dialect, query string, args ...any) (int64, error) {
	if dialect.SupportsReturningID() {
		trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
		if !strings.Contains(strings.ToUpper(trimmed), "RETURNING") {
			trimmed += " RETURNING id"
		}
		var id int64
		if err := exec.QueryRowContext(ctx, dialect.Rebind(trimmed), args...).Scan(&id); err != nil {
			return 0, err
		}
		return id, nil
	}
	res, err := exec.ExecContext(ctx, dialect.Rebind(query), args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func tableExists(ctx context.Context, q sqlRowQuerier, dialect database.Dialect, name string) (bool, error) {
	var count int
	if err := q.QueryRowContext(ctx, dialect.TableExistsQuery(), name).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// VacuumInto writes a consistent snapshot of the database into destPath atomically using a unique sibling temp file.
func (d *DB) VacuumInto(ctx context.Context, destPath string) error {
	if destPath == "" {
		return fmt.Errorf("destination path is required")
	}
	dir := filepath.Dir(destPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create backup directory: %w", err)
		}
	}
	if dir == "" {
		dir = "."
	}
	tf, err := os.CreateTemp(dir, "."+filepath.Base(destPath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp backup file: %w", err)
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	// SQLite VACUUM INTO requires the target path not to exist yet.
	_ = os.Remove(tmpPath)
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := d.sql.ExecContext(ctx, "VACUUM INTO ?", tmpPath); err != nil {
		return fmt.Errorf("vacuum into %q: %w", destPath, err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("commit vacuum snapshot %q: %w", destPath, err)
	}
	return nil
}

// DBSizeBytes returns the database size in bytes using engine-appropriate metadata queries.
func (d *DB) DBSizeBytes(ctx context.Context) (int64, error) {
	switch d.Engine() {
	case database.EnginePostgres:
		var size int64
		if err := d.sql.QueryRowContext(ctx, "SELECT pg_database_size(current_database())").Scan(&size); err != nil {
			return 0, err
		}
		return size, nil
	case database.EngineMySQL:
		var size int64
		if err := d.sql.QueryRowContext(ctx, "SELECT COALESCE(SUM(data_length + index_length), 0) FROM information_schema.tables WHERE table_schema = DATABASE()").Scan(&size); err != nil {
			return 0, err
		}
		return size, nil
	}
	if d.dbPath != "" && d.dbPath != ":memory:" && !strings.HasPrefix(d.dbPath, "file::memory:") {
		info, err := os.Stat(d.dbPath)
		if err == nil {
			size := info.Size()
			if walInfo, walErr := os.Stat(d.dbPath + "-wal"); walErr == nil {
				size += walInfo.Size()
			}
			return size, nil
		}
	}
	var pageCount, pageSize int64
	if err := d.sql.QueryRowContext(ctx, "PRAGMA page_count;").Scan(&pageCount); err != nil {
		return 0, err
	}
	if err := d.sql.QueryRowContext(ctx, "PRAGMA page_size;").Scan(&pageSize); err != nil {
		return 0, err
	}
	return pageCount * pageSize, nil
}
