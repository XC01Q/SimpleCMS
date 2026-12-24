package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	LogicalBackupFormat   = "simplecms-logical-v1"
	maxLogicalBackupBytes = 256 << 20 // 256 MiB
)

var allowedCLIEnvKeys = []string{
	"PATH",
	"HOME",
	"TMPDIR",
	"TEMP",
	"TMP",
	"SystemRoot",
}

// KnownBackupTables lists SimpleCMS tables in parent-before-child FK order.
// Live session and ephemeral challenge/state tables are intentionally excluded.
var KnownBackupTables = []string{
	"schema_migrations",
	"settings",
	"users",
	"media",
	"posts",
	"post_revisions",
	"constructs",
	"construct_health_checks",
	"analytics_events",
	"audit_log",
	"redirects",
	"not_found_log",
	"indexnow_log",
	"roles",
	"permissions",
	"role_permissions",
	"user_roles",
	"user_invites",
	"user_recovery_codes",
	"user_totp",
	"oauth_providers",
	"user_identities",
	"comments",
	"comment_reports",
	"comment_target_settings",
	"reactions",
	"reaction_counts",
	"bookmarks",
	"subscriptions",
	"moderation_submissions",
	"moderation_reports",
	"moderation_actions",
	"notifications",
	"notification_prefs",
	"backup_records",
}

// forbiddenBackupTables are never exported or imported to avoid leaking or injecting live sessions.
var forbiddenBackupTables = map[string]bool{
	"sessions":        true,
	"user_sessions":   true,
	"auth_challenges": true,
	"oauth_states":    true,
}

var allowedBackupTableSet = func() map[string]bool {
	m := make(map[string]bool, len(KnownBackupTables))
	for _, t := range KnownBackupTables {
		m[t] = true
	}
	return m
}()

var reValidSQLIdent = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// LogicalBackup is a portable, engine-independent JSON backup representation.
type LogicalBackup struct {
	Format         string                      `json:"format"`
	Engine         string                      `json:"engine"`
	ExportedAt     string                      `json:"exported_at"`
	SchemaVersions map[string]int              `json:"schema_versions"`
	Tables         map[string][]map[string]any `json:"tables"`
}

// ExportPostgresDump exports a PostgreSQL database using pg_dump.
// Credentials are passed via PGPASSWORD environment variable, never via argv.
func ExportPostgresDump(ctx context.Context, cfg Config, outPath string) error {
	if cfg.effectiveEngine() != EnginePostgres {
		return fmt.Errorf("ExportPostgresDump requires postgres engine, got %q", cfg.Engine)
	}
	if err := cfg.Validate(); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if err := validateCLIConfig(cfg); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if strings.TrimSpace(outPath) == "" {
		return errors.New("output path is required")
	}
	pgDumpPath, err := exec.LookPath("pg_dump")
	if err != nil {
		return errors.New("pg_dump is not installed or not in PATH; install postgresql-client or use ExportLogicalJSON fallback")
	}
	sslMode, err := normalizePostgresTLS(cfg.TLS)
	if err != nil {
		return err
	}

	tmpPath, cleanup, err := prepareAtomicTempFile(outPath)
	if err != nil {
		return err
	}
	defer cleanup()

	args := buildPostgresDumpArgs(cfg, tmpPath)

	// #nosec G204 -- pg_dump binary resolved via exec.LookPath; args validated against leading '-' and control chars.
	cmd := exec.CommandContext(ctx, pgDumpPath, args...)
	cmd.Env = buildMinimalCLIEnv(os.Environ(),
		"PGPASSWORD="+cfg.Password,
		"PGSSLMODE="+sslMode,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pg_dump failed: %s: %w", redactSecretText(strings.TrimSpace(stderr.String()), cfg.Password), redactSecret(err, cfg.Password))
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return fmt.Errorf("commit postgres dump %q: %w", outPath, err)
	}
	return nil
}

// RestorePostgresDump restores a PostgreSQL plain-SQL dump using psql.
// Credentials are passed via PGPASSWORD environment variable, never via argv.
func RestorePostgresDump(ctx context.Context, cfg Config, inPath string) error {
	if cfg.effectiveEngine() != EnginePostgres {
		return fmt.Errorf("RestorePostgresDump requires postgres engine, got %q", cfg.Engine)
	}
	if err := cfg.Validate(); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if err := validateCLIConfig(cfg); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if err := ensureReadableRegularFile(inPath); err != nil {
		return err
	}
	psqlPath, err := exec.LookPath("psql")
	if err != nil {
		return errors.New("psql is not installed or not in PATH; install postgresql-client or use ImportLogicalJSON fallback")
	}
	sslMode, err := normalizePostgresTLS(cfg.TLS)
	if err != nil {
		return err
	}

	args := buildPostgresRestoreArgs(cfg, inPath)

	// #nosec G204 -- psql binary resolved via exec.LookPath; args validated against leading '-' and control chars.
	cmd := exec.CommandContext(ctx, psqlPath, args...)
	cmd.Env = buildMinimalCLIEnv(os.Environ(),
		"PGPASSWORD="+cfg.Password,
		"PGSSLMODE="+sslMode,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("psql restore failed: %s: %w", redactSecretText(strings.TrimSpace(stderr.String()), cfg.Password), redactSecret(err, cfg.Password))
	}
	return nil
}

// ExportMySQLDump exports a MySQL/MariaDB database using mysqldump with --single-transaction --quick.
// Credentials are passed via MYSQL_PWD environment variable, never via argv.
//
// TLS flag note: Oracle MySQL clients accept --ssl-mode=... (see mysqlSSLModeArg),
// whereas MariaDB clients use --ssl / --skip-ssl / --ssl-verify-server-cert instead.
// For cross-platform or MariaDB environments without matching mysqldump flags, use
// ExportLogicalJSON / BackupExporter.
func ExportMySQLDump(ctx context.Context, cfg Config, outPath string) error {
	if cfg.effectiveEngine() != EngineMySQL {
		return fmt.Errorf("ExportMySQLDump requires mysql engine, got %q", cfg.Engine)
	}
	if err := cfg.Validate(); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if err := validateCLIConfig(cfg); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if strings.TrimSpace(outPath) == "" {
		return errors.New("output path is required")
	}
	if _, err := mysqlSSLModeArg(cfg.TLS); err != nil {
		return err
	}
	mysqldumpPath, err := exec.LookPath("mysqldump")
	if err != nil {
		return errors.New("mysqldump is not installed or not in PATH; install mysql-client/mariadb-client or use ExportLogicalJSON fallback")
	}

	tmpPath, cleanup, err := prepareAtomicTempFile(outPath)
	if err != nil {
		return err
	}
	defer cleanup()

	args, err := buildMySQLDumpArgs(cfg, tmpPath)
	if err != nil {
		return err
	}

	// #nosec G204 -- mysqldump binary resolved via exec.LookPath; args validated against leading '-' and control chars.
	cmd := exec.CommandContext(ctx, mysqldumpPath, args...)
	cmd.Env = buildMinimalCLIEnv(os.Environ(), "MYSQL_PWD="+cfg.Password)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("mysqldump failed: %s: %w", redactSecretText(strings.TrimSpace(stderr.String()), cfg.Password), redactSecret(err, cfg.Password))
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return fmt.Errorf("commit mysql dump %q: %w", outPath, err)
	}
	return nil
}

// RestoreMySQLDump restores a MySQL/MariaDB SQL dump using mysql.
// Credentials are passed via MYSQL_PWD environment variable, never via argv.
func RestoreMySQLDump(ctx context.Context, cfg Config, inPath string) error {
	if cfg.effectiveEngine() != EngineMySQL {
		return fmt.Errorf("RestoreMySQLDump requires mysql engine, got %q", cfg.Engine)
	}
	if err := cfg.Validate(); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if err := validateCLIConfig(cfg); err != nil {
		return redactSecret(err, cfg.Password)
	}
	if err := ensureReadableRegularFile(inPath); err != nil {
		return err
	}
	args, err := buildMySQLRestoreArgs(cfg)
	if err != nil {
		return err
	}
	mysqlPath, err := exec.LookPath("mysql")
	if err != nil {
		return errors.New("mysql client is not installed or not in PATH; install mysql-client/mariadb-client or use ImportLogicalJSON fallback")
	}

	// #nosec G304 -- inPath validated as a readable regular file via ensureReadableRegularFile.
	inFile, err := os.Open(inPath)
	if err != nil {
		return fmt.Errorf("open dump file: %w", err)
	}
	defer inFile.Close()

	// #nosec G204 -- mysql binary resolved via exec.LookPath; args validated against leading '-' and control chars.
	cmd := exec.CommandContext(ctx, mysqlPath, args...)
	cmd.Env = buildMinimalCLIEnv(os.Environ(), "MYSQL_PWD="+cfg.Password)
	cmd.Stdin = inFile
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("mysql restore failed: %s: %w", redactSecretText(strings.TrimSpace(stderr.String()), cfg.Password), redactSecret(err, cfg.Password))
	}
	return nil
}

// ExportLogicalJSON exports known SimpleCMS tables and schema versions as deterministic JSON,
// omitting live sessions/challenges and scrubbing plaintext secret settings.
func ExportLogicalJSON(ctx context.Context, db *DB, outPath string) (*LogicalBackup, error) {
	if db == nil || db.sql == nil {
		return nil, errors.New("database is not open")
	}
	if strings.TrimSpace(outPath) == "" {
		return nil, errors.New("output path is required")
	}

	backup := &LogicalBackup{
		Format:         LogicalBackupFormat,
		Engine:         string(db.Engine()),
		ExportedAt:     time.Now().UTC().Format(time.RFC3339),
		SchemaVersions: make(map[string]int),
		Tables:         make(map[string][]map[string]any),
	}

	dialect := db.Dialect()

	tx, err := db.sql.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin logical export snapshot tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if exists, err := tableExists(ctx, tx, dialect, "schema_migrations"); err == nil && exists {
		rows, err := tx.QueryContext(ctx, "SELECT module, MAX(version) FROM schema_migrations GROUP BY module")
		if err != nil {
			return nil, fmt.Errorf("read schema_migrations versions: %w", err)
		}
		for rows.Next() {
			var mod string
			var ver int
			if err := rows.Scan(&mod, &ver); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan schema version: %w", err)
			}
			backup.SchemaVersions[mod] = ver
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}

	for _, table := range KnownBackupTables {
		if forbiddenBackupTables[table] {
			continue
		}
		exists, err := tableExists(ctx, tx, dialect, table)
		if err != nil {
			return nil, fmt.Errorf("check table %q: %w", table, err)
		}
		if !exists {
			continue
		}
		rows, err := queryTableRows(ctx, tx, table)
		if err != nil {
			return nil, fmt.Errorf("export table %q: %w", table, err)
		}
		if len(rows) > 0 {
			backup.Tables[table] = rows
		} else {
			backup.Tables[table] = []map[string]any{}
		}
	}
	_ = tx.Commit()

	payload, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal logical backup: %w", err)
	}
	payload = append(payload, '\n')

	tmpPath, cleanup, err := prepareAtomicTempFile(outPath)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	if err := os.WriteFile(tmpPath, payload, 0o600); err != nil {
		return nil, fmt.Errorf("write logical backup temp file: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return nil, fmt.Errorf("commit logical backup %q: %w", outPath, err)
	}
	return backup, nil
}

// ImportLogicalJSON safely imports a logical JSON backup inside a single transaction.
// Only allowlisted SimpleCMS tables and valid SQL identifiers are accepted.
// Cross-engine imports are permitted for documented logical migration workflows.
func ImportLogicalJSON(ctx context.Context, db *DB, inPath string) (*LogicalBackup, error) {
	return importLogicalJSON(ctx, db, inPath, "")
}

func importLogicalJSON(ctx context.Context, db *DB, inPath, expectedEngine string) (*LogicalBackup, error) {
	if db == nil || db.sql == nil {
		return nil, errors.New("database is not open")
	}
	if err := ensureReadableRegularFile(inPath); err != nil {
		return nil, err
	}
	// #nosec G304 -- inPath validated as a readable regular file via ensureReadableRegularFile.
	inFile, err := os.Open(inPath)
	if err != nil {
		return nil, fmt.Errorf("open logical backup: %w", err)
	}
	defer inFile.Close()

	raw, err := io.ReadAll(io.LimitReader(inFile, maxLogicalBackupBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read logical backup: %w", err)
	}
	if int64(len(raw)) > maxLogicalBackupBytes {
		return nil, fmt.Errorf("logical backup exceeds maximum allowed size (%d bytes)", maxLogicalBackupBytes)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var backup LogicalBackup
	if err := dec.Decode(&backup); err != nil {
		return nil, fmt.Errorf("decode logical backup: %w", err)
	}
	if backup.Format != LogicalBackupFormat {
		return nil, fmt.Errorf("unsupported backup format %q (expected %q)", backup.Format, LogicalBackupFormat)
	}
	if expected := strings.TrimSpace(expectedEngine); expected != "" {
		want := NormalizeEngine(expected)
		rawGot := strings.TrimSpace(backup.Engine)
		if rawGot == "" {
			return nil, fmt.Errorf("backup engine metadata is missing (expected %q)", want)
		}
		got := NormalizeEngine(rawGot)
		if !strings.EqualFold(string(got), string(want)) {
			return nil, fmt.Errorf("backup engine %q does not match active engine %q; use the portable logical JSON migration workflow (ImportLogicalJSON) for cross-engine migration", rawGot, want)
		}
	}

	for table := range backup.Tables {
		if forbiddenBackupTables[table] {
			return nil, fmt.Errorf("backup contains forbidden ephemeral table %q", table)
		}
		if !allowedBackupTableSet[table] || !reValidSQLIdent.MatchString(table) {
			return nil, fmt.Errorf("backup contains unknown or invalid table %q", table)
		}
	}

	dialect := db.Dialect()

	// Pre-check which backup tables exist in the target schema before entering the transaction.
	targetTables := make(map[string]bool)
	for _, table := range KnownBackupTables {
		if _, present := backup.Tables[table]; !present {
			continue
		}
		exists, err := tableExists(ctx, db.sql, dialect, table)
		if err != nil {
			return nil, fmt.Errorf("check target table %q: %w", table, err)
		}
		if exists {
			targetTables[table] = true
		}
	}

	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin logical import tx: %w", err)
	}

	// Clear target tables in reverse FK order, preserving excluded sensitive settings keys.
	for i := len(KnownBackupTables) - 1; i >= 0; i-- {
		table := KnownBackupTables[i]
		if !targetTables[table] {
			continue
		}
		if table == "settings" {
			if err := deleteNonExcludedSettings(ctx, tx, dialect); err != nil {
				_ = tx.Rollback()
				return nil, fmt.Errorf("clear table %q before import: %w", table, err)
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("clear table %q before import: %w", table, err)
		}
	}

	// Insert rows in parent-first FK order.
	for _, table := range KnownBackupTables {
		if !targetTables[table] {
			continue
		}
		rows := backup.Tables[table]
		for rowIdx, row := range rows {
			if shouldSkipSensitiveRow(table, row) {
				continue
			}
			cols := make([]string, 0, len(row))
			for col := range row {
				if !reValidSQLIdent.MatchString(col) {
					_ = tx.Rollback()
					return nil, fmt.Errorf("invalid column name %q in table %q", col, table)
				}
				cols = append(cols, col)
			}
			if len(cols) == 0 {
				continue
			}
			sort.Strings(cols)

			quotedCols := make([]string, len(cols))
			placeholders := make([]string, len(cols))
			args := make([]any, len(cols))
			for i, col := range cols {
				quotedCols[i] = `"` + col + `"`
				placeholders[i] = "?"
				args[i] = normalizeJSONValueForEngine(row[col], db.Engine())
			}
			query := dialect.Rebind(fmt.Sprintf(
				"INSERT INTO %s (%s) VALUES (%s)",
				table,
				strings.Join(quotedCols, ", "),
				strings.Join(placeholders, ", "),
			))
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				_ = tx.Rollback()
				return nil, fmt.Errorf("insert row %d into %q: %w", rowIdx, table, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit logical import: %w", err)
	}
	return &backup, nil
}

type sqlQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func tableExists(ctx context.Context, q sqlQueryer, dialect Dialect, table string) (bool, error) {
	var count int
	if err := q.QueryRowContext(ctx, dialect.TableExistsQuery(), table).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func queryTableRows(ctx context.Context, q sqlQueryer, table string) ([]map[string]any, error) {
	if !allowedBackupTableSet[table] || !reValidSQLIdent.MatchString(table) {
		return nil, fmt.Errorf("disallowed table %q", table)
	}
	// #nosec G202 -- table name is strictly validated against allowedBackupTableSet and reValidSQLIdent above.
	rows, err := q.QueryContext(ctx, "SELECT * FROM "+table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var result []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		record := make(map[string]any, len(cols))
		for i, col := range cols {
			v := vals[i]
			if b, ok := v.([]byte); ok {
				record[col] = string(b)
			} else if t, ok := v.(time.Time); ok {
				record[col] = t.UTC().Format(time.RFC3339Nano)
			} else {
				record[col] = v
			}
		}
		if shouldSkipSensitiveRow(table, record) {
			continue
		}
		scrubPlaintextSecrets(table, record)
		result = append(result, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

var sensitiveSettingSubstrings = []string{
	"secret",
	"challenge_secret",
	"analytics_salt",
	"password",
	"smtp_pass",
	"api_token",
	"api_key",
	"metrics_token",
	"signing_key",
	"private_key",
	"session_key",
	"cf_token",
	"cloudflare_token",
	"turnstile_secret",
}

func isExcludedSettingKey(rawKey string) bool {
	key := strings.ToLower(strings.TrimSpace(rawKey))
	if key == "" {
		return false
	}
	if strings.HasSuffix(key, "_enc") || strings.HasPrefix(key, "cf_") {
		return true
	}
	for _, needle := range sensitiveSettingSubstrings {
		if strings.Contains(key, needle) {
			return true
		}
	}
	return false
}

func shouldSkipSensitiveRow(table string, row map[string]any) bool {
	if table != "settings" {
		return false
	}
	rawKey, ok := row["key"]
	if !ok || rawKey == nil {
		return false
	}
	return isExcludedSettingKey(fmt.Sprint(rawKey))
}

func deleteNonExcludedSettings(ctx context.Context, tx *sql.Tx, dialect Dialect) error {
	rows, err := tx.QueryContext(ctx, `SELECT "key" FROM settings`)
	if err != nil {
		return err
	}
	var toDelete []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			_ = rows.Close()
			return err
		}
		if !isExcludedSettingKey(k) {
			toDelete = append(toDelete, k)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	delQuery := dialect.Rebind(`DELETE FROM settings WHERE "key" = ?`)
	for _, k := range toDelete {
		if _, err := tx.ExecContext(ctx, delQuery, k); err != nil {
			return err
		}
	}
	return nil
}

func scrubPlaintextSecrets(table string, row map[string]any) {
	if table == "oauth_providers" {
		if _, ok := row["client_secret"]; ok {
			row["client_secret"] = ""
		}
	}
	for k := range row {
		lk := strings.ToLower(k)
		if lk == "password" || lk == "client_secret" || lk == "signing_secret" || lk == "session_secret" {
			row[k] = ""
		}
	}
}

func normalizeJSONValueForEngine(v any, engine Engine) any {
	if num, ok := v.(json.Number); ok {
		if i, err := num.Int64(); err == nil {
			return i
		}
		if f, err := num.Float64(); err == nil {
			return f
		}
		return num.String()
	}
	if engine != EngineSQLite {
		if s, ok := v.(string); ok && len(s) >= 20 && strings.ContainsRune(s, 'T') {
			if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
				return t.UTC()
			}
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return t.UTC()
			}
		}
	}
	return v
}

func prepareAtomicTempFile(destPath string) (string, func(), error) {
	dir := filepath.Dir(destPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return "", func() {}, fmt.Errorf("create backup directory: %w", err)
		}
	}
	if dir == "" {
		dir = "."
	}
	tf, err := os.CreateTemp(dir, "."+filepath.Base(destPath)+".*.tmp")
	if err != nil {
		return "", func() {}, fmt.Errorf("create temp backup file: %w", err)
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	return tmpPath, cleanup, nil
}

func ensureReadableRegularFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("input path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat input file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("input path %q is not a regular file", path)
	}
	return nil
}

func validateCLIConfig(cfg Config) error {
	checks := []struct {
		field string
		value string
	}{
		{"host", strings.TrimSpace(cfg.Host)},
		{"user", strings.TrimSpace(cfg.User)},
		{"database name", strings.TrimSpace(cfg.Name)},
	}
	for _, c := range checks {
		if strings.HasPrefix(c.value, "-") {
			return fmt.Errorf("%s must not start with '-'", c.field)
		}
	}
	return nil
}

func buildMinimalCLIEnv(baseEnv []string, extra ...string) []string {
	out := make([]string, 0, len(allowedCLIEnvKeys)+len(extra))
	for _, kv := range baseEnv {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		k := kv[:eq]
		for _, allowed := range allowedCLIEnvKeys {
			if strings.EqualFold(k, allowed) {
				out = append(out, kv)
				break
			}
		}
	}
	return append(out, extra...)
}

func mysqlSSLModeArg(rawTLS string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(rawTLS))
	switch mode {
	case "", "prefer", "preferred":
		return "--ssl-mode=PREFERRED", nil
	case "disable", "false":
		return "--ssl-mode=DISABLED", nil
	case "require", "true":
		return "--ssl-mode=REQUIRED", nil
	case "verify-ca":
		return "--ssl-mode=VERIFY_CA", nil
	case "verify-full":
		return "--ssl-mode=VERIFY_IDENTITY", nil
	default:
		return "", fmt.Errorf("invalid mysql TLS mode %q (allowed: disable, false, prefer, preferred, require, true, verify-ca, verify-full)", rawTLS)
	}
}

func buildPostgresDumpArgs(cfg Config, outPath string) []string {
	return []string{
		"--format=plain",
		"--no-owner",
		"--no-acl",
		"--host=" + strings.TrimSpace(cfg.Host),
		"--port=" + strconv.Itoa(cfg.effectivePort()),
		"--username=" + strings.TrimSpace(cfg.User),
		"--dbname=" + strings.TrimSpace(cfg.Name),
		"--file=" + outPath,
	}
}

func buildPostgresRestoreArgs(cfg Config, inPath string) []string {
	return []string{
		"--set", "ON_ERROR_STOP=1",
		"--host=" + strings.TrimSpace(cfg.Host),
		"--port=" + strconv.Itoa(cfg.effectivePort()),
		"--username=" + strings.TrimSpace(cfg.User),
		"--dbname=" + strings.TrimSpace(cfg.Name),
		"--file=" + inPath,
	}
}

func buildMySQLDumpArgs(cfg Config, outPath string) ([]string, error) {
	sslArg, err := mysqlSSLModeArg(cfg.TLS)
	if err != nil {
		return nil, err
	}
	return []string{
		"--single-transaction",
		"--quick",
		sslArg,
		"--host=" + strings.TrimSpace(cfg.Host),
		"--port=" + strconv.Itoa(cfg.effectivePort()),
		"--user=" + strings.TrimSpace(cfg.User),
		"--result-file=" + outPath,
		"--",
		strings.TrimSpace(cfg.Name),
	}, nil
}

func buildMySQLRestoreArgs(cfg Config) ([]string, error) {
	sslArg, err := mysqlSSLModeArg(cfg.TLS)
	if err != nil {
		return nil, err
	}
	return []string{
		sslArg,
		"--host=" + strings.TrimSpace(cfg.Host),
		"--port=" + strconv.Itoa(cfg.effectivePort()),
		"--user=" + strings.TrimSpace(cfg.User),
		"--",
		strings.TrimSpace(cfg.Name),
	}, nil
}

func redactSecretText(msg, secret string) string {
	if secret == "" || msg == "" {
		return msg
	}
	for _, variant := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
		if variant != "" {
			msg = strings.ReplaceAll(msg, variant, "[REDACTED]")
		}
	}
	return msg
}
