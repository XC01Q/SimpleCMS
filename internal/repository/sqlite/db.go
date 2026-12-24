package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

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

// DBSizeBytes returns the on-disk size of the SQLite database in bytes (or page_count * page_size for in-memory).
func (d *DB) DBSizeBytes(ctx context.Context) (int64, error) {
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
