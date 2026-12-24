package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

const (
	defaultPingTimeout     = 5 * time.Second
	defaultPoolMaxOpen     = 25
	defaultPoolMaxIdle     = 5
	defaultPoolMaxLifetime = 30 * time.Minute
)

// DB wraps a *sql.DB connection pool alongside its engine and SQL dialect.
type DB struct {
	sql     *sql.DB
	engine  Engine
	dialect Dialect
	summary string
	dbPath  string
}

// Open validates cfg, opens the database pool, configures pooling defaults, and verifies connectivity.
// Passwords are never included in returned errors.
func Open(ctx context.Context, cfg Config) (*DB, error) {
	driverName, dsn, err := BuildDSN(cfg)
	if err != nil {
		return nil, err
	}

	engine := cfg.effectiveEngine()
	dbPath := ""
	if engine == EngineSQLite {
		dbPath = strings.TrimSpace(cfg.Path)
		if err := validateSQLitePath(dbPath); err != nil {
			return nil, err
		}
		if !isSQLiteMemory(dbPath) {
			dir := filepath.Dir(dbPath)
			if dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o750); err != nil {
					return nil, fmt.Errorf("create db directory %q: %w", dir, redactSecret(err, cfg.Password))
				}
			}
		}
	}

	sqlDB, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s database: %w", engine, redactSecret(err, cfg.Password))
	}

	applyPoolConfig(sqlDB, engine, dbPath, cfg)

	pingCtx, cancel := withShortTimeout(ctx, defaultPingTimeout)
	defer cancel()

	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping %s database (%s): %w", engine, RedactedSummary(cfg), redactSecret(err, cfg.Password))
	}

	if engine == EngineSQLite {
		if _, err := sqlDB.ExecContext(pingCtx, "PRAGMA foreign_keys = ON;"); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("enable sqlite foreign_keys: %w", redactSecret(err, cfg.Password))
		}
		if !isSQLiteMemory(dbPath) {
			if _, err := sqlDB.ExecContext(pingCtx, "PRAGMA journal_mode = WAL;"); err != nil {
				_ = sqlDB.Close()
				return nil, fmt.Errorf("enable sqlite WAL mode: %w", redactSecret(err, cfg.Password))
			}
		}
	}

	return &DB{
		sql:     sqlDB,
		engine:  engine,
		dialect: DialectFor(engine),
		summary: RedactedSummary(cfg),
		dbPath:  dbPath,
	}, nil
}

// TestConnection validates cfg, opens a short-lived connection, pings it with a 5s timeout,
// and closes it without running any migrations.
func TestConnection(ctx context.Context, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if cfg.effectiveEngine() == EngineSQLite {
		if err := validateSQLitePath(strings.TrimSpace(cfg.Path)); err != nil {
			return err
		}
	}
	testCtx, cancel := withShortTimeout(ctx, defaultPingTimeout)
	defer cancel()

	db, err := Open(testCtx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := db.Ping(testCtx); err != nil {
		return fmt.Errorf("ping %s database (%s): %w", cfg.effectiveEngine(), RedactedSummary(cfg), redactSecret(err, cfg.Password))
	}
	return nil
}

func applyPoolConfig(sqlDB *sql.DB, engine Engine, dbPath string, cfg Config) {
	maxOpen := cfg.MaxOpenConns
	maxIdle := cfg.MaxIdleConns
	maxLife := cfg.ConnMaxLifetime

	switch engine {
	case EngineSQLite:
		if isSQLiteMemory(dbPath) {
			if maxOpen <= 0 {
				maxOpen = 1
			}
			if maxIdle <= 0 {
				maxIdle = 1
			}
		} else {
			if maxOpen <= 0 {
				maxOpen = 4
			}
			if maxIdle <= 0 {
				maxIdle = 4
			}
		}
	default:
		if maxOpen <= 0 {
			maxOpen = defaultPoolMaxOpen
		}
		if maxIdle <= 0 {
			maxIdle = defaultPoolMaxIdle
		}
		if maxLife <= 0 {
			maxLife = defaultPoolMaxLifetime
		}
	}

	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxIdle)
	if maxLife > 0 {
		sqlDB.SetConnMaxLifetime(maxLife)
	}
}

func validateSQLitePath(dbPath string) error {
	if dbPath == "" {
		return errors.New("sqlite database path must not be empty")
	}
	if containsControlChars(dbPath) {
		return errors.New("sqlite database path contains invalid control characters")
	}
	if dbPath == ":memory:" {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(dbPath), "file:") {
		return errors.New("sqlite URI schemes (file:) are not allowed")
	}
	return nil
}

func withShortTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= d {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// SQL returns the underlying *sql.DB handle.
func (d *DB) SQL() *sql.DB {
	if d == nil {
		return nil
	}
	return d.sql
}

// Engine returns the database engine identifier.
func (d *DB) Engine() Engine {
	if d == nil {
		return EngineSQLite
	}
	return d.engine
}

// Dialect returns the SQL dialect helper for this connection.
func (d *DB) Dialect() Dialect {
	if d == nil || d.dialect == nil {
		return DialectFor(EngineSQLite)
	}
	return d.dialect
}

// RedactedSummary returns a safe connection summary without secrets.
func (d *DB) RedactedSummary() string {
	if d == nil {
		return ""
	}
	return d.summary
}

// Ping verifies database connectivity.
func (d *DB) Ping(ctx context.Context) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("database is not open")
	}
	return d.sql.PingContext(ctx)
}

// Close closes the underlying connection pool.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}
