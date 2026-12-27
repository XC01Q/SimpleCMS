package sqlite

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/database"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type migrationFile struct {
	version int
	name    string
	sql     string
}

// Migrate applies any pending embedded core SQL migrations inside transactions.
func (d *DB) Migrate(ctx context.Context) error {
	return d.MigrateModule(ctx, "core", migrationsFS)
}

// MigrateModule applies any pending module-scoped SQL migrations in fsys under schema_migrations(module, version).
func (d *DB) MigrateModule(ctx context.Context, moduleID string, fsys fs.FS) error {
	moduleID = strings.TrimSpace(moduleID)
	if moduleID == "" {
		return fmt.Errorf("module ID is required for migrations")
	}
	if err := d.ensureMigrationsTable(ctx); err != nil {
		return err
	}
	if fsys == nil {
		return nil
	}

	migrations, err := loadMigrationsFS(fsys, false)
	if err != nil {
		return fmt.Errorf("load migrations for module %q: %w", moduleID, err)
	}
	if len(migrations) == 0 {
		return nil
	}

	applied, err := d.appliedVersions(ctx, moduleID)
	if err != nil {
		return err
	}

	dialect := d.Dialect()
	engine := d.Engine()
	isSQLite := engine == database.EngineSQLite

	if engine == database.EngineMySQL {
		release, err := d.acquireMySQLMigrationLock(ctx)
		if err != nil {
			return err
		}
		defer release()
		applied, err = d.appliedVersions(ctx, moduleID)
		if err != nil {
			return err
		}
	}

	appliedAny := false
	defer func() {
		if appliedAny {
			d.BumpSchemaEpoch()
		}
	}()

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}

		tx, err := d.sql.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin %s migration %d (%s): %w", moduleID, m.version, m.name, err)
		}

		if engine == database.EnginePostgres {
			if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext('simplecms_migrations'))"); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("acquire postgres migration lock: %w", err)
			}
			var exists int
			checkSQL := dialect.Rebind("SELECT COUNT(*) FROM schema_migrations WHERE module = ? AND version = ?")
			if err := tx.QueryRowContext(ctx, checkSQL, moduleID, m.version).Scan(&exists); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("check %s migration %d (%s): %w", moduleID, m.version, m.name, err)
			}
			if exists > 0 {
				_ = tx.Commit()
				continue
			}
		}

		if isSQLite {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("execute %s migration %d (%s): %w", moduleID, m.version, m.name, err)
			}
		} else {
			translated := dialect.TranslateDDL(m.sql)
			for _, stmt := range database.SplitStatements(translated) {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					if dialect.Engine() == database.EngineMySQL && database.IsMySQLExistingIndex(m.sql, stmt, err) {
						continue
					}
					_ = tx.Rollback()
					return fmt.Errorf("execute %s migration %d (%s): %w", moduleID, m.version, m.name, err)
				}
			}
		}

		insertSQL := buildMigrationInsertSQL(dialect)
		if _, err := tx.ExecContext(ctx, insertSQL, moduleID, m.version, m.name); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record %s migration %d (%s): %w", moduleID, m.version, m.name, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit %s migration %d (%s): %w", moduleID, m.version, m.name, err)
		}
		appliedAny = true
	}

	return nil
}

func buildMigrationInsertSQL(dialect database.Dialect) string {
	switch dialect.Engine() {
	case database.EnginePostgres:
		return dialect.Rebind("INSERT INTO schema_migrations (module, version, name) VALUES (?, ?, ?) ON CONFLICT (module, version) DO NOTHING")
	case database.EngineMySQL:
		return dialect.InsertIgnorePrefix() + " schema_migrations (module, version, name) VALUES (?, ?, ?)"
	default:
		return "INSERT INTO schema_migrations (module, version, name) VALUES (?, ?, ?)"
	}
}

func (d *DB) acquireMySQLMigrationLock(ctx context.Context) (func(), error) {
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire mysql migration connection: %w", err)
	}
	var gotLock int
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK('simplecms_migrations', 30)").Scan(&gotLock); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("acquire mysql migration lock: %w", err)
	}
	if gotLock != 1 {
		_ = conn.Close()
		return nil, fmt.Errorf("timed out waiting for mysql migration lock")
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(releaseCtx, "SELECT RELEASE_LOCK('simplecms_migrations')")
		_ = conn.Close()
	}, nil
}

// RollbackModule executes descending *.down.sql scripts for moduleID down to targetVersion.
func (d *DB) RollbackModule(ctx context.Context, moduleID string, fsys fs.FS, targetVersion int) error {
	moduleID = strings.TrimSpace(moduleID)
	if moduleID == "" || fsys == nil {
		return nil
	}
	if err := d.ensureMigrationsTable(ctx); err != nil {
		return err
	}

	downs, err := loadMigrationsFS(fsys, true)
	if err != nil {
		return fmt.Errorf("load down migrations for %q: %w", moduleID, err)
	}
	applied, err := d.appliedVersions(ctx, moduleID)
	if err != nil {
		return err
	}

	sort.Slice(downs, func(i, j int) bool {
		return downs[i].version > downs[j].version
	})

	rolledBackAny := false
	defer func() {
		if rolledBackAny {
			d.BumpSchemaEpoch()
		}
	}()
	dialect := d.Dialect()
	isSQLite := d.Engine() == database.EngineSQLite

	for _, m := range downs {
		if m.version <= targetVersion || !applied[m.version] {
			continue
		}
		tx, err := d.sql.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin rollback %s v%d: %w", moduleID, m.version, err)
		}
		if isSQLite {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("execute rollback %s v%d (%s): %w", moduleID, m.version, m.name, err)
			}
		} else {
			translated := dialect.TranslateDDL(m.sql)
			for _, stmt := range database.SplitStatements(translated) {
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					if dialect.Engine() == database.EngineMySQL && database.IsMySQLExistingIndex(m.sql, stmt, err) {
						continue
					}
					_ = tx.Rollback()
					return fmt.Errorf("execute rollback %s v%d (%s): %w", moduleID, m.version, m.name, err)
				}
			}
		}
		deleteSQL := dialect.Rebind("DELETE FROM schema_migrations WHERE module = ? AND version = ?")
		if _, err := tx.ExecContext(ctx, deleteSQL, moduleID, m.version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("delete rollback record %s v%d: %w", moduleID, m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit rollback %s v%d: %w", moduleID, m.version, err)
		}
		rolledBackAny = true
	}
	return nil
}

// ModuleSchemaVersion returns the highest applied migration version for moduleID (0 if none).
func (d *DB) ModuleSchemaVersion(ctx context.Context, moduleID string) (int, error) {
	if err := d.ensureMigrationsTable(ctx); err != nil {
		return 0, err
	}
	var ver int
	query := d.Dialect().Rebind("SELECT COALESCE(MAX(version), 0) FROM schema_migrations WHERE module = ?")
	err := d.sql.QueryRowContext(ctx, query, moduleID).Scan(&ver)
	return ver, err
}

func (d *DB) ensureMigrationsTable(ctx context.Context) error {
	const createTableSQL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	module     TEXT NOT NULL DEFAULT 'core',
	version    INTEGER NOT NULL,
	name       TEXT NOT NULL,
	applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (module, version)
);`
	stmt := d.Dialect().TranslateDDL(createTableSQL)
	if _, err := d.sql.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	if d.Engine() != database.EngineSQLite {
		return nil
	}

	hasModuleCol, err := d.tableHasColumn(ctx, "schema_migrations", "module")
	if err != nil {
		return err
	}
	if hasModuleCol {
		return nil
	}

	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("upgrade schema_migrations begin: %w", err)
	}
	stmts := []string{
		`CREATE TABLE schema_migrations_v2 (
			module     TEXT NOT NULL DEFAULT 'core',
			version    INTEGER NOT NULL,
			name       TEXT NOT NULL,
			applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (module, version)
		);`,
		`INSERT INTO schema_migrations_v2 (module, version, name, applied_at)
		 SELECT 'core', version, name, applied_at FROM schema_migrations;`,
		`DROP TABLE schema_migrations;`,
		`ALTER TABLE schema_migrations_v2 RENAME TO schema_migrations;`,
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("upgrade schema_migrations: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("upgrade schema_migrations commit: %w", err)
	}
	return nil
}

func (d *DB) tableHasColumn(ctx context.Context, tableName, colName string) (bool, error) {
	cols, err := d.TableColumns(ctx, tableName)
	if err != nil {
		return false, err
	}
	for _, name := range cols {
		if strings.EqualFold(name, colName) {
			return true, nil
		}
	}
	return false, nil
}

func (d *DB) appliedVersions(ctx context.Context, moduleID string) (map[int]bool, error) {
	query := d.Dialect().Rebind("SELECT version FROM schema_migrations WHERE module = ?")
	rows, err := d.sql.QueryContext(ctx, query, moduleID)
	if err != nil {
		return nil, fmt.Errorf("query schema_migrations (%s): %w", moduleID, err)
	}
	defer rows.Close()

	applied := make(map[int]bool)
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("scan migration version: %w", err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate schema_migrations: %w", err)
	}
	return applied, nil
}

func loadMigrationsFS(fsys fs.FS, wantDown bool) ([]migrationFile, error) {
	var migrations []migrationFile
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".sql") {
			return nil
		}
		isDown := strings.HasSuffix(d.Name(), ".down.sql")
		if isDown != wantDown {
			return nil
		}
		parts := strings.SplitN(d.Name(), "_", 2)
		if len(parts) < 2 {
			return fmt.Errorf("invalid migration filename %q: expected NNNN_name.sql", path.Base(p))
		}
		ver, err := strconv.Atoi(parts[0])
		if err != nil {
			return fmt.Errorf("parse migration version in %q: %w", d.Name(), err)
		}
		content, err := fs.ReadFile(fsys, p)
		if err != nil {
			return fmt.Errorf("read migration %q: %w", p, err)
		}
		migrations = append(migrations, migrationFile{
			version: ver,
			name:    d.Name(),
			sql:     string(content),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].version < migrations[j].version
	})
	return migrations, nil
}
