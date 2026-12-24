package cms

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"github.com/simplecms/simplecms/internal/domain"
)

const (
	// BackupManifestName is the filename of the JSON manifest inside every backup archive.
	BackupManifestName = "manifest.json"
	// SQLiteBackupDBName is the filename of the SQLite snapshot inside every SQLite backup archive.
	SQLiteBackupDBName = "simplecms.db"

	// BackupStatusOK marks a completed, verified backup archive.
	BackupStatusOK = "ok"
	// BackupStatusFailed marks a failed backup attempt.
	BackupStatusFailed = "failed"

	// Setting keys used by BackupManager for status and scheduled backups.
	SettingBackupScheduleHours  = "backup_schedule_hours"
	SettingBackupRetentionCount = "backup_retention_count"
	SettingBackupLastStatus     = "backup_last_status"
	SettingBackupLastAt         = "backup_last_at"
	SettingBackupLastError      = "backup_last_error"

	defaultMaxRestoreBytes int64 = 512 << 20 // 512 MiB
	defaultMaxRestoreFiles       = 10000
	defaultSchedulerTick         = 15 * time.Minute
	maxBackupErrorMsgLen         = 300
	maxManifestSizeBytes   int64 = 4 << 20 // 4 MiB
)

// DBExporter is an optional interface implemented by non-SQLite database engines
// (such as PostgreSQL or MySQL) so BackupManager can export and restore dumps
// without importing concrete database driver packages.
type DBExporter interface {
	Engine() string
	ExportBackup(ctx context.Context, destPath string) error
	RestoreBackup(ctx context.Context, srcPath string) error
}

type liveSQLiteProvider interface {
	SQL() *sql.DB
}

var (
	reSafeSQLiteIdent      = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	preservedRestoreTables = map[string]bool{
		"backup_records":    true,
		"sessions":          true,
		"user_sessions":     true,
		"schema_migrations": true,
		"module_migrations": true,
		"auth_challenges":   true,
		"oauth_states":      true,
	}
	criticalRestoreTables = []string{
		"users",
		"settings",
		"schema_migrations",
	}
	orphanedRuntimeUserTables = []string{
		"sessions",
		"user_sessions",
		"auth_challenges",
	}
)

// #nosec G101 -- SQL NOT IN filter listing setting key names to preserve during restore; contains no credentials.
const preservedSecretSettingsFilter = `key NOT IN ('session_secret', 'user_session_secret', 'csrf_secret', 'challenge_secret', 'analytics_salt')`

// BackupManifest describes the contents and integrity metadata stored as
// manifest.json inside every backup archive created by BackupManager.
type BackupManifest struct {
	ID         string    `json:"id"`
	Engine     string    `json:"engine"`
	CreatedAt  time.Time `json:"created_at"`
	DBFilename string    `json:"db_filename"`
	Included   []string  `json:"included"`
	Excluded   []string  `json:"excluded"`
	SHA256DB   string    `json:"sha256_db"`
	MediaCount int       `json:"media_count"`
	Notes      string    `json:"notes,omitempty"`
}

// BackupManagerConfig configures a BackupManager.
type BackupManagerConfig struct {
	BackupDir        string
	MediaDir         string
	DBPath           string
	BackupStore      domain.BackupStore
	Records          domain.BackupRecordRepository
	Posts            domain.PostRepository
	Media            domain.MediaRepository
	Settings         domain.SettingsRepository
	Audit            domain.AuditRepository
	DBExporter       DBExporter
	BeforeSQLiteSwap func(ctx context.Context) error
	AfterSQLiteSwap  func(ctx context.Context) error
	MaxRestoreBytes  int64
	MaxRestoreFiles  int
}

// BackupManager coordinates mutex-serialized backup creation, listing, download
// resolution, deletion, retention pruning, scheduling, and hardened staged restore.
type BackupManager struct {
	mu               sync.Mutex
	backupDir        string
	mediaDir         string
	dbPath           string
	engine           string
	backupStore      domain.BackupStore
	records          domain.BackupRecordRepository
	posts            domain.PostRepository
	media            domain.MediaRepository
	settings         domain.SettingsRepository
	audit            domain.AuditRepository
	dbExporter       DBExporter
	beforeSQLiteSwap func(ctx context.Context) error
	afterSQLiteSwap  func(ctx context.Context) error
	maxRestoreBytes  int64
	maxRestoreFiles  int
	schedulerTick    time.Duration
	now              func() time.Time
}

// NewBackupManager initializes a BackupManager and ensures BackupDir exists with 0o750 perms.
func NewBackupManager(cfg BackupManagerConfig) (*BackupManager, error) {
	if strings.TrimSpace(cfg.BackupDir) == "" {
		return nil, fmt.Errorf("%w: backup directory is required", domain.ErrValidation)
	}
	absBackupDir, err := filepath.Abs(cfg.BackupDir)
	if err != nil {
		return nil, fmt.Errorf("resolve backup directory: %w", err)
	}
	if err := os.MkdirAll(absBackupDir, 0o750); err != nil {
		return nil, fmt.Errorf("create backup directory: %w", err)
	}

	var absMediaDir string
	if strings.TrimSpace(cfg.MediaDir) != "" {
		absMediaDir, err = filepath.Abs(cfg.MediaDir)
		if err != nil {
			return nil, fmt.Errorf("resolve media directory: %w", err)
		}
	}

	var absDBPath string
	if strings.TrimSpace(cfg.DBPath) != "" && cfg.DBPath != ":memory:" && !strings.HasPrefix(cfg.DBPath, "file::memory:") {
		absDBPath, err = filepath.Abs(cfg.DBPath)
		if err != nil {
			return nil, fmt.Errorf("resolve db path: %w", err)
		}
	} else {
		absDBPath = cfg.DBPath
	}

	engine := "sqlite"
	if cfg.DBExporter != nil {
		e := sanitizeEngineName(cfg.DBExporter.Engine())
		if e != "" {
			engine = e
		}
	}

	maxBytes := cfg.MaxRestoreBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxRestoreBytes
	}
	maxFiles := cfg.MaxRestoreFiles
	if maxFiles <= 0 {
		maxFiles = defaultMaxRestoreFiles
	}

	return &BackupManager{
		backupDir:        absBackupDir,
		mediaDir:         absMediaDir,
		dbPath:           absDBPath,
		engine:           engine,
		backupStore:      cfg.BackupStore,
		records:          cfg.Records,
		posts:            cfg.Posts,
		media:            cfg.Media,
		settings:         cfg.Settings,
		audit:            cfg.Audit,
		dbExporter:       cfg.DBExporter,
		beforeSQLiteSwap: cfg.BeforeSQLiteSwap,
		afterSQLiteSwap:  cfg.AfterSQLiteSwap,
		maxRestoreBytes:  maxBytes,
		maxRestoreFiles:  maxFiles,
		schedulerTick:    defaultSchedulerTick,
		now:              time.Now,
	}, nil
}

// CreateBackup creates a new backup archive atomically, persists its metadata record,
// updates backup status settings, records an audit event, and runs retention pruning.
func (m *BackupManager) CreateBackup(ctx context.Context, actor string) (*domain.BackupRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.createBackupLocked(ctx, actor, true)
}

func (m *BackupManager) createBackupLocked(ctx context.Context, actor string, pruneAfter bool) (*domain.BackupRecord, error) {
	now := m.now().UTC()
	id := uuid.NewString()
	shortID := strings.ReplaceAll(id, "-", "")[:8]
	filename := fmt.Sprintf("simplecms-%s-%s.zip", now.Format("20060102T150405Z"), shortID)
	destPath := filepath.Join(m.backupDir, filename)

	recordFailure := func(origErr error) (*domain.BackupRecord, error) {
		msg := sanitizeBackupError(origErr)
		if m.records != nil {
			_ = m.records.Create(ctx, &domain.BackupRecord{
				ID:        id,
				Filename:  "",
				Engine:    m.engine,
				SizeBytes: 0,
				Status:    BackupStatusFailed,
				ErrorMsg:  msg,
				CreatedAt: now,
			})
		}
		m.setBackupStatus(ctx, BackupStatusFailed, now, msg)
		m.recordAudit(ctx, actor, "backup.create", id, BackupStatusFailed, msg)
		return nil, origErr
	}

	if err := os.MkdirAll(m.backupDir, 0o750); err != nil {
		return recordFailure(fmt.Errorf("ensure backup dir: %w", err))
	}

	stageDir, err := os.MkdirTemp(m.backupDir, ".simplecms-backup-stage-*")
	if err != nil {
		return recordFailure(fmt.Errorf("create staging dir: %w", err))
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	var (
		dbFilename string
		tables     []string
	)
	if m.dbExporter != nil {
		dbFilename = fmt.Sprintf("database-%s.dump", m.engine)
		stagedDBPath := filepath.Join(stageDir, dbFilename)
		if err := m.dbExporter.ExportBackup(ctx, stagedDBPath); err != nil {
			return recordFailure(fmt.Errorf("export %s backup: %w", m.engine, err))
		}
		info, err := os.Lstat(stagedDBPath)
		if err != nil || !info.Mode().IsRegular() {
			return recordFailure(fmt.Errorf("exported %s backup is missing or non-regular", m.engine))
		}
	} else {
		if m.backupStore == nil {
			return recordFailure(errors.New("sqlite backup store is not configured"))
		}
		dbFilename = SQLiteBackupDBName
		stagedDBPath := filepath.Join(stageDir, dbFilename)
		if err := m.backupStore.VacuumInto(ctx, stagedDBPath); err != nil {
			return recordFailure(fmt.Errorf("vacuum snapshot: %w", err))
		}
		if err := scrubBackupSnapshot(ctx, stagedDBPath); err != nil {
			return recordFailure(fmt.Errorf("scrub backup snapshot: %w", err))
		}
		tables, err = listSQLiteTables(ctx, stagedDBPath)
		if err != nil {
			return recordFailure(fmt.Errorf("list snapshot tables: %w", err))
		}
	}

	stagedDBPath := filepath.Join(stageDir, dbFilename)
	sha256DB, err := sha256File(stagedDBPath)
	if err != nil {
		return recordFailure(fmt.Errorf("hash backup database: %w", err))
	}

	tmpZip, err := os.CreateTemp(m.backupDir, ".simplecms-backup-*.zip.tmp")
	if err != nil {
		return recordFailure(fmt.Errorf("create temp backup archive: %w", err))
	}
	tmpZipPath := tmpZip.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmpZip.Close()
			_ = os.Remove(tmpZipPath)
		}
	}()
	if err := os.Chmod(tmpZipPath, 0o600); err != nil && runtime.GOOS != "windows" {
		return recordFailure(fmt.Errorf("chmod temp backup archive: %w", err))
	}

	hasher := sha256.New()
	cw := &countingWriter{w: io.MultiWriter(tmpZip, hasher)}
	zw := zip.NewWriter(cw)

	if err := addFileToZip(zw, stagedDBPath, dbFilename); err != nil {
		_ = zw.Close()
		return recordFailure(fmt.Errorf("archive database: %w", err))
	}

	mediaCount := 0
	if m.media != nil && m.mediaDir != "" {
		mediaList, err := m.media.List(ctx)
		if err != nil {
			_ = zw.Close()
			return recordFailure(fmt.Errorf("list media for backup: %w", err))
		}
		added := make(map[string]struct{})
		for _, item := range mediaList {
			for _, fname := range []string{item.StoredName, item.DitheredName} {
				if fname == "" {
					continue
				}
				base := filepath.Base(fname)
				if _, seen := added[base]; seen {
					continue
				}
				fullPath, err := containedJoin(m.mediaDir, base)
				if err != nil {
					continue
				}
				info, statErr := os.Lstat(fullPath)
				if statErr != nil || !info.Mode().IsRegular() {
					continue
				}
				if err := addFileToZip(zw, fullPath, "media/"+base); err != nil {
					_ = zw.Close()
					return recordFailure(fmt.Errorf("archive media %q: %w", base, err))
				}
				added[base] = struct{}{}
				mediaCount++
			}
		}
	}

	included := make([]string, 0, len(tables)+3)
	included = append(included, dbFilename)
	for _, t := range tables {
		included = append(included, "table:"+t)
	}
	if mediaCount > 0 {
		included = append(included, "media/*")
	}
	included = append(included, BackupManifestName)

	manifest := BackupManifest{
		ID:         id,
		Engine:     m.engine,
		CreatedAt:  now,
		DBFilename: dbFilename,
		Included:   included,
		Excluded:   defaultExcludedItems(),
		SHA256DB:   sha256DB,
		MediaCount: mediaCount,
		Notes:      "Encrypted secrets (*_enc columns, e.g. TOTP and OAuth client secrets) are preserved in encrypted form and require the same SIMPLECMS_SECRET to decrypt after restore.",
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		return recordFailure(fmt.Errorf("marshal manifest: %w", err))
	}
	mw, err := zw.Create(BackupManifestName)
	if err != nil {
		_ = zw.Close()
		return recordFailure(fmt.Errorf("create manifest entry: %w", err))
	}
	if _, err := mw.Write(manifestBytes); err != nil {
		_ = zw.Close()
		return recordFailure(fmt.Errorf("write manifest entry: %w", err))
	}

	if err := zw.Close(); err != nil {
		return recordFailure(fmt.Errorf("finalize backup archive: %w", err))
	}
	if err := tmpZip.Sync(); err != nil {
		return recordFailure(fmt.Errorf("sync backup archive: %w", err))
	}
	if err := tmpZip.Close(); err != nil {
		return recordFailure(fmt.Errorf("close backup archive: %w", err))
	}
	if err := os.Chmod(tmpZipPath, 0o600); err != nil && runtime.GOOS != "windows" {
		return recordFailure(fmt.Errorf("chmod backup archive: %w", err))
	}

	if err := os.Rename(tmpZipPath, destPath); err != nil {
		return recordFailure(fmt.Errorf("commit backup archive: %w", err))
	}
	committed = true

	summary := fmt.Sprintf("db:%s (%d tables), media:%d, manifest", dbFilename, len(tables), mediaCount)
	if len(tables) == 0 && m.dbExporter != nil {
		summary = fmt.Sprintf("db:%s, media:%d, manifest", dbFilename, mediaCount)
	}

	rec := &domain.BackupRecord{
		ID:              id,
		Filename:        filename,
		Engine:          m.engine,
		SizeBytes:       cw.n,
		SHA256:          hex.EncodeToString(hasher.Sum(nil)),
		Status:          BackupStatusOK,
		ErrorMsg:        "",
		IncludedSummary: summary,
		CreatedAt:       now,
	}

	if m.records != nil {
		if err := m.records.Create(ctx, rec); err != nil {
			_ = os.Remove(destPath)
			msg := sanitizeBackupError(err)
			m.setBackupStatus(ctx, BackupStatusFailed, now, msg)
			m.recordAudit(ctx, actor, "backup.create", id, BackupStatusFailed, msg)
			return nil, fmt.Errorf("record backup metadata: %w", err)
		}
	}

	m.setBackupStatus(ctx, BackupStatusOK, now, "")
	m.recordAudit(ctx, actor, "backup.create", id, BackupStatusOK, summary)

	if pruneAfter && m.settings != nil {
		keepCount := m.effectiveRetentionCount(ctx)
		if keepCount > 0 {
			if _, err := m.pruneLocked(ctx, keepCount, actor); err != nil {
				m.recordAudit(ctx, actor, "backup.prune", "retention", BackupStatusFailed, sanitizeBackupError(err))
			}
		}
	}

	return rec, nil
}

// ListBackups returns all persisted backup metadata records.
func (m *BackupManager) ListBackups(ctx context.Context) ([]domain.BackupRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.records == nil {
		return []domain.BackupRecord{}, nil
	}
	return m.records.List(ctx)
}

// ResolveDownloadPath validates id, performs a strict DB lookup, and enforces
// containment inside BackupDir to prevent path traversal or symlink escape.
func (m *BackupManager) ResolveDownloadPath(ctx context.Context, id string) (fullPath, downloadName string, err error) {
	if !isSafeBackupID(id) || m.records == nil {
		return "", "", domain.ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.records.Get(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return "", "", domain.ErrNotFound
		}
		return "", "", err
	}
	if rec == nil || rec.Filename == "" {
		return "", "", domain.ErrNotFound
	}

	resolved, err := containedJoin(m.backupDir, rec.Filename)
	if err != nil {
		return "", "", domain.ErrNotFound
	}
	if err := ensureContainedRegularFile(m.backupDir, resolved); err != nil {
		return "", "", domain.ErrNotFound
	}
	return resolved, rec.Filename, nil
}

// DeleteBackup safely removes a backup archive (containment-checked) and its DB record.
func (m *BackupManager) DeleteBackup(ctx context.Context, id, actor string) error {
	if !isSafeBackupID(id) || m.records == nil {
		return domain.ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.records.Get(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrNotFound
		}
		return err
	}
	if rec == nil {
		return domain.ErrNotFound
	}

	if rec.Filename != "" {
		resolved, err := containedJoin(m.backupDir, rec.Filename)
		if err != nil {
			return domain.ErrNotFound
		}
		info, statErr := os.Lstat(resolved)
		switch {
		case statErr == nil:
			if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
				return fmt.Errorf("%w: backup target is not a regular file", domain.ErrValidation)
			}
			if err := verifyRealPathContainment(m.backupDir, resolved); err != nil {
				return domain.ErrNotFound
			}
			if err := os.Remove(resolved); err != nil {
				return fmt.Errorf("remove backup file: %w", err)
			}
		case errors.Is(statErr, os.ErrNotExist):
			// File already removed; clean up metadata record.
		default:
			return fmt.Errorf("stat backup file: %w", statErr)
		}
	}

	if err := m.records.Delete(ctx, id); err != nil {
		return err
	}
	m.recordAudit(ctx, actor, "backup.delete", id, BackupStatusOK, rec.Filename)
	return nil
}

// RestoreBackup performs a hardened staged restore of the archive identified by id.
// It verifies the archive SHA-256 (when recorded), blocks zip-slip/symlinks/archive bombs,
// validates database integrity (PRAGMA integrity_check for SQLite), creates a pre-restore
// safety snapshot, and atomically swaps files with rollback on failure.
func (m *BackupManager) RestoreBackup(ctx context.Context, id, actor string) error {
	if !isSafeBackupID(id) || m.records == nil {
		return domain.ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.records.Get(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrNotFound
		}
		return err
	}
	if rec == nil || rec.Filename == "" {
		return domain.ErrNotFound
	}

	fail := func(err error) error {
		m.recordAudit(ctx, actor, "backup.restore", id, BackupStatusFailed, sanitizeBackupError(err))
		return err
	}

	archivePath, err := containedJoin(m.backupDir, rec.Filename)
	if err != nil {
		return domain.ErrNotFound
	}
	if err := ensureContainedRegularFile(m.backupDir, archivePath); err != nil {
		return domain.ErrNotFound
	}

	expected := strings.ToLower(strings.TrimSpace(rec.SHA256))
	if expected == "" {
		return fail(fmt.Errorf("%w: backup archive SHA-256 is missing; refusing unverified restore", domain.ErrValidation))
	}
	actualSHA, err := sha256File(archivePath)
	if err != nil {
		return fail(fmt.Errorf("hash backup archive: %w", err))
	}
	if subtle.ConstantTimeCompare([]byte(actualSHA), []byte(expected)) != 1 {
		return fail(fmt.Errorf("%w: backup archive SHA-256 mismatch", domain.ErrValidation))
	}

	stageDir, err := os.MkdirTemp(m.backupDir, ".simplecms-restore-*")
	if err != nil {
		return fail(fmt.Errorf("create restore staging dir: %w", err))
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	if err := m.extractArchiveSafe(archivePath, stageDir); err != nil {
		return fail(err)
	}

	manifest, hasManifest, err := readBackupManifest(stageDir)
	if err != nil {
		return fail(err)
	}

	dbFilename := SQLiteBackupDBName
	if hasManifest {
		if manifest.Engine != "" && sanitizeEngineName(manifest.Engine) != sanitizeEngineName(m.engine) {
			return fail(fmt.Errorf("%w: direct cross-engine archive restore from %q to %q is not supported; use the portable logical JSON migration workflow instead", domain.ErrValidation, manifest.Engine, m.engine))
		}
		if manifest.DBFilename != "" {
			cleanDB, err := validateArchiveEntryPath(manifest.DBFilename, false)
			if err != nil || strings.Contains(cleanDB, "/") {
				return fail(fmt.Errorf("%w: invalid database filename in manifest", domain.ErrValidation))
			}
			dbFilename = cleanDB
		}
	} else if m.dbExporter != nil {
		return fail(fmt.Errorf("%w: missing %s for %s backup", domain.ErrValidation, BackupManifestName, m.engine))
	}

	stagedDBPath, err := containedJoin(stageDir, dbFilename)
	if err != nil {
		return fail(fmt.Errorf("%w: invalid staged database path", domain.ErrValidation))
	}
	dbInfo, err := os.Lstat(stagedDBPath)
	if err != nil || !dbInfo.Mode().IsRegular() || dbInfo.Size() == 0 {
		return fail(fmt.Errorf("%w: backup archive is missing database file %q", domain.ErrValidation, dbFilename))
	}

	if hasManifest && manifest.SHA256DB != "" {
		actualDBSHA, err := sha256File(stagedDBPath)
		if err != nil {
			return fail(fmt.Errorf("hash staged database: %w", err))
		}
		expectedDB := strings.ToLower(strings.TrimSpace(manifest.SHA256DB))
		if subtle.ConstantTimeCompare([]byte(actualDBSHA), []byte(expectedDB)) != 1 {
			return fail(fmt.Errorf("%w: staged database SHA-256 mismatch", domain.ErrValidation))
		}
	}

	stagedMediaDir := filepath.Join(stageDir, "media")
	hasStagedMedia := false
	if info, statErr := os.Stat(stagedMediaDir); statErr == nil && info.IsDir() {
		hasStagedMedia = true
	}

	var safetyID string
	if m.dbExporter != nil {
		safetyRec, err := m.createBackupLocked(ctx, "pre-restore", false)
		if err != nil {
			return fail(fmt.Errorf("create pre-restore safety backup: %w", err))
		}
		safetyID = safetyRec.Filename

		if err := m.dbExporter.RestoreBackup(ctx, stagedDBPath); err != nil {
			return fail(fmt.Errorf("restore %s database: %w", m.engine, err))
		}
		if m.mediaDir != "" {
			if err := m.swapMediaDir(stagedMediaDir, hasStagedMedia); err != nil {
				return fail(fmt.Errorf("swap media directory: %w", err))
			}
		}
	} else {
		if m.dbPath == "" || m.dbPath == ":memory:" || strings.HasPrefix(m.dbPath, "file::memory:") {
			return fail(fmt.Errorf("%w: sqlite restore requires a file-backed database path", domain.ErrValidation))
		}
		if err := verifySQLiteHeaderAndIntegrity(ctx, stagedDBPath); err != nil {
			return fail(err)
		}

		safetyRec, err := m.createBackupLocked(ctx, "pre-restore", false)
		if err != nil {
			return fail(fmt.Errorf("create pre-restore safety backup: %w", err))
		}
		safetyID = safetyRec.Filename

		if m.beforeSQLiteSwap == nil {
			if p, ok := m.backupStore.(liveSQLiteProvider); ok && p.SQL() != nil {
				if err := m.restoreSQLiteInPlace(ctx, p.SQL(), stagedDBPath); err != nil {
					return fail(fmt.Errorf("restore sqlite database in place: %w", err))
				}
				if m.mediaDir != "" {
					if err := m.swapMediaDir(stagedMediaDir, hasStagedMedia); err != nil {
						return fail(fmt.Errorf("swap media directory: %w", err))
					}
				}
			} else if err := m.swapSQLiteAndMedia(ctx, stagedDBPath, stagedMediaDir, hasStagedMedia); err != nil {
				return fail(fmt.Errorf("swap sqlite database and media: %w", err))
			}
		} else if err := m.swapSQLiteAndMedia(ctx, stagedDBPath, stagedMediaDir, hasStagedMedia); err != nil {
			return fail(fmt.Errorf("swap sqlite database and media: %w", err))
		}
	}

	detail := fmt.Sprintf("restored=%s safety=%s", rec.Filename, safetyID)
	m.recordAudit(ctx, actor, "backup.restore", id, BackupStatusOK, detail)
	return nil
}

// Prune removes the oldest "ok" backups beyond keepCount.
// If keepCount <= 0, pruning is skipped and (0, nil) is returned.
func (m *BackupManager) Prune(ctx context.Context, keepCount int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pruneLocked(ctx, keepCount, "retention")
}

func (m *BackupManager) pruneLocked(ctx context.Context, keepCount int, actor string) (int, error) {
	if keepCount <= 0 || m.records == nil {
		return 0, nil
	}

	all, err := m.records.List(ctx)
	if err != nil {
		return 0, err
	}

	var okRecords []domain.BackupRecord
	for _, r := range all {
		if r.Status == BackupStatusOK {
			okRecords = append(okRecords, r)
		}
	}
	if len(okRecords) <= keepCount {
		return 0, nil
	}

	sort.Slice(okRecords, func(i, j int) bool {
		if okRecords[i].CreatedAt.Equal(okRecords[j].CreatedAt) {
			return okRecords[i].ID > okRecords[j].ID
		}
		return okRecords[i].CreatedAt.After(okRecords[j].CreatedAt)
	})

	removed := 0
	for _, r := range okRecords[keepCount:] {
		if r.Filename != "" {
			resolved, err := containedJoin(m.backupDir, r.Filename)
			if err != nil {
				return removed, fmt.Errorf("%w: refusing to prune unsafe filename %q", domain.ErrValidation, r.Filename)
			}
			info, statErr := os.Lstat(resolved)
			switch {
			case statErr == nil:
				if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
					return removed, fmt.Errorf("%w: refusing to prune non-regular file %q", domain.ErrValidation, r.Filename)
				}
				if err := verifyRealPathContainment(m.backupDir, resolved); err != nil {
					return removed, err
				}
				if err := os.Remove(resolved); err != nil {
					return removed, fmt.Errorf("prune backup file: %w", err)
				}
			case errors.Is(statErr, os.ErrNotExist):
				// Already absent.
			default:
				return removed, fmt.Errorf("stat backup file for prune: %w", statErr)
			}
		}
		if err := m.records.Delete(ctx, r.ID); err != nil {
			return removed, err
		}
		removed++
	}

	if removed > 0 {
		m.recordAudit(ctx, actor, "backup.prune", "retention", BackupStatusOK, fmt.Sprintf("pruned=%d kept=%d", removed, keepCount))
	}
	return removed, nil
}

// CheckAndRunScheduled checks backup_schedule_hours and backup_last_at settings
// and triggers a backup when due.
func (m *BackupManager) CheckAndRunScheduled(ctx context.Context) error {
	if m.settings == nil {
		return nil
	}
	hours := m.readIntSetting(ctx, SettingBackupScheduleHours)
	if hours <= 0 {
		return nil
	}

	interval := time.Duration(hours) * time.Hour
	if lastRaw, err := m.settings.Get(ctx, SettingBackupLastAt); err == nil && strings.TrimSpace(lastRaw) != "" {
		lastAt, parseErr := parseBackupTimestamp(lastRaw)
		if parseErr == nil && m.now().UTC().Sub(lastAt.UTC()) < interval {
			return nil
		}
	}

	_, err := m.CreateBackup(ctx, "scheduler")
	return err
}

// RunScheduler runs CheckAndRunScheduled periodically until ctx is cancelled.
func (m *BackupManager) RunScheduler(ctx context.Context) error {
	if ctx.Err() != nil {
		return nil
	}
	_ = m.CheckAndRunScheduled(ctx)

	tick := m.schedulerTick
	if tick <= 0 {
		tick = defaultSchedulerTick
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_ = m.CheckAndRunScheduled(ctx)
		}
	}
}

func (m *BackupManager) extractArchiveSafe(archivePath, stageDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("%w: open backup zip: %v", domain.ErrValidation, err)
	}
	defer func() { _ = zr.Close() }()

	if len(zr.File) > m.maxRestoreFiles {
		return fmt.Errorf("%w: archive exceeds max file count (%d)", domain.ErrValidation, m.maxRestoreFiles)
	}

	absStage, err := filepath.Abs(stageDir)
	if err != nil {
		return err
	}

	var totalBytes int64
	for _, f := range zr.File {
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: archive contains symlink entry %q", domain.ErrValidation, f.Name)
		}
		if mode.IsDir() {
			if _, err := validateArchiveEntryPath(f.Name, true); err != nil {
				return err
			}
			continue
		}
		if !mode.IsRegular() {
			return fmt.Errorf("%w: archive contains non-regular entry %q", domain.ErrValidation, f.Name)
		}

		cleanRel, err := validateArchiveEntryPath(f.Name, false)
		if err != nil {
			return err
		}

		remaining := m.maxRestoreBytes - totalBytes
		if remaining < 0 {
			return fmt.Errorf("%w: archive exceeds max extracted bytes (%d)", domain.ErrValidation, m.maxRestoreBytes)
		}
		if f.UncompressedSize64 > uint64(math.MaxInt64) || int64(f.UncompressedSize64) > remaining {
			return fmt.Errorf("%w: archive entry %q exceeds max extracted bytes (%d)", domain.ErrValidation, cleanRel, m.maxRestoreBytes)
		}

		destPath := filepath.Join(absStage, filepath.FromSlash(cleanRel))
		if !isPathWithinDir(absStage, destPath) {
			return fmt.Errorf("%w: archive entry escapes staging dir: %q", domain.ErrValidation, f.Name)
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
			return fmt.Errorf("create staged parent dir: %w", err)
		}

		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("%w: open archive entry %q: %v", domain.ErrValidation, cleanRel, err)
		}

		// #nosec G304 -- destPath is validated via validateArchiveEntryPath and isPathWithinDir(absStage, destPath).
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("%w: create staged entry %q: %v", domain.ErrValidation, cleanRel, err)
		}

		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		closeOutErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			_ = os.Remove(destPath)
			return fmt.Errorf("%w: extract archive entry %q: %v", domain.ErrValidation, cleanRel, copyErr)
		}
		if closeOutErr != nil {
			_ = os.Remove(destPath)
			return fmt.Errorf("close staged entry %q: %w", cleanRel, closeOutErr)
		}
		if n > remaining {
			_ = os.Remove(destPath)
			return fmt.Errorf("%w: archive exceeds max extracted bytes (%d)", domain.ErrValidation, m.maxRestoreBytes)
		}
		totalBytes += n
	}

	return nil
}

func (m *BackupManager) restoreSQLiteInPlace(ctx context.Context, liveDB *sql.DB, stagedDBPath string) error {
	conn, err := liveDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire live sqlite connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`); err != nil {
		return fmt.Errorf("disable foreign keys: %w", err)
	}
	fkDisabled := true
	defer func() {
		if fkDisabled {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys = ON;`)
		}
	}()

	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS restore_src`, stagedDBPath); err != nil {
		return fmt.Errorf("attach staged sqlite db: %w", err)
	}
	attached := true
	defer func() {
		if attached {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `DETACH DATABASE restore_src`)
		}
	}()

	if err := checkSQLiteIntegrity(ctx, conn, "restore_src"); err != nil {
		return err
	}

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("begin immediate restore tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		}
	}()

	mainTables, err := listSchemaUserTables(ctx, conn, "main")
	if err != nil {
		return fmt.Errorf("list main tables: %w", err)
	}
	srcTables, err := listSchemaUserTables(ctx, conn, "restore_src")
	if err != nil {
		return fmt.Errorf("list staged tables: %w", err)
	}

	for _, required := range criticalRestoreTables {
		if !srcTables[required] {
			return fmt.Errorf("%w: staged backup is missing required table %q", domain.ErrValidation, required)
		}
	}
	if mainTables["schema_migrations"] {
		mainVer, err := readCoreSchemaVersion(ctx, conn, "main")
		if err != nil {
			return fmt.Errorf("read main schema version: %w", err)
		}
		srcVer, err := readCoreSchemaVersion(ctx, conn, "restore_src")
		if err != nil {
			return fmt.Errorf("read staged schema version: %w", err)
		}
		if srcVer > mainVer {
			return fmt.Errorf("%w: staged backup core schema version (%d) is newer than active database schema version (%d)", domain.ErrValidation, srcVer, mainVer)
		}
	}

	var commonTables []string
	commonTableSet := make(map[string]bool)
	for name := range mainTables {
		if !srcTables[name] || preservedRestoreTables[name] || name == "sqlite_sequence" {
			continue
		}
		if !reSafeSQLiteIdent.MatchString(name) {
			return fmt.Errorf("%w: invalid table identifier %q", domain.ErrValidation, name)
		}
		commonTables = append(commonTables, name)
		commonTableSet[name] = true
	}
	sort.Strings(commonTables)

	for _, table := range commonTables {
		mainCols, err := listTableColumns(ctx, conn, "main", table)
		if err != nil {
			return fmt.Errorf("inspect main.%s columns: %w", table, err)
		}
		srcCols, err := listTableColumns(ctx, conn, "restore_src", table)
		if err != nil {
			return fmt.Errorf("inspect restore_src.%s columns: %w", table, err)
		}
		srcColSet := make(map[string]bool, len(srcCols))
		for _, c := range srcCols {
			srcColSet[c] = true
		}
		var quotedCols []string
		for _, c := range mainCols {
			if !srcColSet[c] {
				continue
			}
			if !reSafeSQLiteIdent.MatchString(c) {
				return fmt.Errorf("%w: invalid column identifier %q in table %q", domain.ErrValidation, c, table)
			}
			quotedCols = append(quotedCols, `"`+c+`"`)
		}
		if len(quotedCols) == 0 {
			continue
		}
		colList := strings.Join(quotedCols, ", ")
		if table == "settings" {
			// #nosec G201 -- table name is literal "settings" and filter uses constant keys.
			if _, err := conn.ExecContext(ctx, `DELETE FROM main."settings" WHERE `+preservedSecretSettingsFilter); err != nil {
				return fmt.Errorf("clear main.settings: %w", err)
			}
			// #nosec G201 -- column names validated against reSafeSQLiteIdent; filter uses constant keys.
			ins := fmt.Sprintf(`INSERT INTO main."settings" (%s) SELECT %s FROM restore_src."settings" WHERE %s`, colList, colList, preservedSecretSettingsFilter)
			if _, err := conn.ExecContext(ctx, ins); err != nil {
				return fmt.Errorf("restore main.settings: %w", err)
			}
			continue
		}
		// #nosec G201 -- table name validated against reSafeSQLiteIdent and common table set.
		if _, err := conn.ExecContext(ctx, fmt.Sprintf(`DELETE FROM main."%s"`, table)); err != nil {
			return fmt.Errorf("clear main.%s: %w", table, err)
		}
		// #nosec G201 -- table and column names validated against reSafeSQLiteIdent.
		ins := fmt.Sprintf(`INSERT INTO main."%s" (%s) SELECT %s FROM restore_src."%s"`, table, colList, colList, table)
		if _, err := conn.ExecContext(ctx, ins); err != nil {
			return fmt.Errorf("restore main.%s: %w", table, err)
		}
	}

	if err := refreshSQLiteSequences(ctx, conn, commonTableSet); err != nil {
		return err
	}

	if err := pruneOrphanedRuntimeRows(ctx, conn, mainTables); err != nil {
		return err
	}

	if err := checkSQLiteForeignKeys(ctx, conn, "main"); err != nil {
		return err
	}

	if err := checkSQLiteIntegrity(ctx, conn, "main"); err != nil {
		return err
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("commit in-place restore tx: %w", err)
	}
	committed = true

	if _, err := conn.ExecContext(ctx, `DETACH DATABASE restore_src`); err != nil {
		return fmt.Errorf("detach staged sqlite db: %w", err)
	}
	attached = false

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON;`); err != nil {
		return fmt.Errorf("re-enable foreign keys: %w", err)
	}
	fkDisabled = false

	if _, err := conn.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE);`); err != nil {
		return fmt.Errorf("checkpoint WAL after restore: %w", err)
	}
	return nil
}

func listSchemaUserTables(ctx context.Context, conn *sql.Conn, schema string) (map[string]bool, error) {
	if schema != "main" && schema != "restore_src" {
		return nil, fmt.Errorf("invalid schema %q", schema)
	}
	// #nosec G201 -- schema strictly allowlisted to "main" or "restore_src".
	query := fmt.Sprintf(`SELECT name FROM %s.sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%%'`, schema)
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

func listTableColumns(ctx context.Context, conn *sql.Conn, schema, table string) ([]string, error) {
	if schema != "main" && schema != "restore_src" {
		return nil, fmt.Errorf("invalid schema %q", schema)
	}
	if !reSafeSQLiteIdent.MatchString(table) {
		return nil, fmt.Errorf("%w: invalid table identifier %q", domain.ErrValidation, table)
	}
	// #nosec G201 -- schema allowlisted and table validated against reSafeSQLiteIdent.
	query := fmt.Sprintf(`PRAGMA %s.table_info("%s")`, schema, table)
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var cols []string
	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			defaultVal any
			pk         int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultVal, &pk); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

func schemaHasTable(ctx context.Context, conn *sql.Conn, schema, table string) (bool, error) {
	if schema != "main" && schema != "restore_src" {
		return false, fmt.Errorf("invalid schema %q", schema)
	}
	// #nosec G201 -- schema allowlisted to "main" or "restore_src"; table name is parameterized.
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s.sqlite_master WHERE type = 'table' AND name = ?`, schema)
	var count int
	if err := conn.QueryRowContext(ctx, query, table).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func readCoreSchemaVersion(ctx context.Context, conn *sql.Conn, schema string) (int, error) {
	if schema != "main" && schema != "restore_src" {
		return 0, fmt.Errorf("invalid schema %q", schema)
	}
	cols, err := listTableColumns(ctx, conn, schema, "schema_migrations")
	if err != nil {
		return 0, err
	}
	var query string
	if slices.Contains(cols, "module") {
		// #nosec G201 -- schema strictly allowlisted to "main" or "restore_src".
		query = fmt.Sprintf(`SELECT COALESCE(MAX(version), 0) FROM %s.schema_migrations WHERE module = 'core'`, schema)
	} else {
		// #nosec G201 -- schema strictly allowlisted to "main" or "restore_src".
		query = fmt.Sprintf(`SELECT COALESCE(MAX(version), 0) FROM %s.schema_migrations`, schema)
	}
	var ver int
	if err := conn.QueryRowContext(ctx, query).Scan(&ver); err != nil {
		return 0, err
	}
	return ver, nil
}

func pruneOrphanedRuntimeRows(ctx context.Context, conn *sql.Conn, mainTables map[string]bool) error {
	if !mainTables["users"] {
		return nil
	}
	userCols, err := listTableColumns(ctx, conn, "main", "users")
	if err != nil {
		return fmt.Errorf("inspect main.users columns: %w", err)
	}
	if !slices.Contains(userCols, "id") {
		return nil
	}
	for _, table := range orphanedRuntimeUserTables {
		if !mainTables[table] || !reSafeSQLiteIdent.MatchString(table) {
			continue
		}
		cols, err := listTableColumns(ctx, conn, "main", table)
		if err != nil {
			return fmt.Errorf("inspect main.%s columns: %w", table, err)
		}
		if !slices.Contains(cols, "user_id") {
			continue
		}
		// #nosec G201 -- table name comes strictly from orphanedRuntimeUserTables and passes reSafeSQLiteIdent.
		query := fmt.Sprintf(`DELETE FROM main."%s" WHERE user_id IS NOT NULL AND user_id NOT IN (SELECT id FROM main."users")`, table)
		if _, err := conn.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("prune orphaned rows from main.%s: %w", table, err)
		}
	}
	return nil
}

func checkSQLiteForeignKeys(ctx context.Context, conn *sql.Conn, schema string) error {
	if schema != "main" && schema != "restore_src" {
		return fmt.Errorf("invalid schema %q", schema)
	}
	// #nosec G201 -- schema strictly allowlisted to "main" or "restore_src".
	rows, err := conn.QueryContext(ctx, fmt.Sprintf(`PRAGMA %s.foreign_key_check;`, schema))
	if err != nil {
		return fmt.Errorf("%w: sqlite foreign_key_check failed: %v", domain.ErrValidation, err)
	}
	defer func() { _ = rows.Close() }()

	var violations []string
	for rows.Next() {
		var (
			table  string
			rowid  sql.NullInt64
			parent string
			fkid   int
		)
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("%w: scan foreign_key_check result: %v", domain.ErrValidation, err)
		}
		if len(violations) < 10 {
			if rowid.Valid {
				violations = append(violations, fmt.Sprintf("%s(rowid=%d)->%s", table, rowid.Int64, parent))
			} else {
				violations = append(violations, fmt.Sprintf("%s->%s", table, parent))
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: iterate foreign_key_check result: %v", domain.ErrValidation, err)
	}
	if len(violations) > 0 {
		return fmt.Errorf("%w: sqlite foreign_key_check failed: %s", domain.ErrValidation, strings.Join(violations, "; "))
	}
	return nil
}

func checkSQLiteIntegrity(ctx context.Context, conn *sql.Conn, schema string) error {
	if schema != "main" && schema != "restore_src" {
		return fmt.Errorf("invalid schema %q", schema)
	}
	// #nosec G201 -- schema strictly allowlisted to "main" or "restore_src".
	rows, err := conn.QueryContext(ctx, fmt.Sprintf(`PRAGMA %s.integrity_check;`, schema))
	if err != nil {
		return fmt.Errorf("%w: sqlite integrity_check failed: %v", domain.ErrValidation, err)
	}
	defer func() { _ = rows.Close() }()

	var results []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return fmt.Errorf("%w: scan integrity_check result: %v", domain.ErrValidation, err)
		}
		results = append(results, strings.TrimSpace(line))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: iterate integrity_check result: %v", domain.ErrValidation, err)
	}
	if len(results) != 1 || !strings.EqualFold(results[0], "ok") {
		return fmt.Errorf("%w: sqlite integrity_check failed: %s", domain.ErrValidation, strings.Join(results, "; "))
	}
	return nil
}

func refreshSQLiteSequences(ctx context.Context, conn *sql.Conn, restoredTables map[string]bool) error {
	mainHas, err := schemaHasTable(ctx, conn, "main", "sqlite_sequence")
	if err != nil || !mainHas {
		return err
	}
	srcHas, err := schemaHasTable(ctx, conn, "restore_src", "sqlite_sequence")
	if err != nil || !srcHas {
		return err
	}

	mainRows, err := conn.QueryContext(ctx, `SELECT name FROM main.sqlite_sequence`)
	if err != nil {
		return fmt.Errorf("read main sqlite_sequence: %w", err)
	}
	var toDelete []string
	for mainRows.Next() {
		var name string
		if err := mainRows.Scan(&name); err != nil {
			_ = mainRows.Close()
			return err
		}
		if restoredTables[name] && !preservedRestoreTables[name] {
			toDelete = append(toDelete, name)
		}
	}
	if err := mainRows.Err(); err != nil {
		_ = mainRows.Close()
		return err
	}
	if err := mainRows.Close(); err != nil {
		return err
	}

	for _, name := range toDelete {
		if _, err := conn.ExecContext(ctx, `DELETE FROM main.sqlite_sequence WHERE name = ?`, name); err != nil {
			return fmt.Errorf("delete main sqlite_sequence for %q: %w", name, err)
		}
	}

	type seqRow struct {
		name string
		seq  int64
	}
	srcRows, err := conn.QueryContext(ctx, `SELECT name, seq FROM restore_src.sqlite_sequence`)
	if err != nil {
		return fmt.Errorf("read staged sqlite_sequence: %w", err)
	}
	var toInsert []seqRow
	for srcRows.Next() {
		var sr seqRow
		if err := srcRows.Scan(&sr.name, &sr.seq); err != nil {
			_ = srcRows.Close()
			return err
		}
		if restoredTables[sr.name] && !preservedRestoreTables[sr.name] {
			toInsert = append(toInsert, sr)
		}
	}
	if err := srcRows.Err(); err != nil {
		_ = srcRows.Close()
		return err
	}
	if err := srcRows.Close(); err != nil {
		return err
	}

	for _, sr := range toInsert {
		if _, err := conn.ExecContext(ctx, `INSERT INTO main.sqlite_sequence (name, seq) VALUES (?, ?)`, sr.name, sr.seq); err != nil {
			return fmt.Errorf("insert main sqlite_sequence for %q: %w", sr.name, err)
		}
	}
	return nil
}

func (m *BackupManager) swapSQLiteAndMedia(ctx context.Context, stagedDBPath, stagedMediaDir string, hasStagedMedia bool) error {
	rollbackDir, err := os.MkdirTemp(m.backupDir, ".simplecms-rollback-*")
	if err != nil {
		return fmt.Errorf("create rollback dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(rollbackDir) }()

	if m.beforeSQLiteSwap != nil {
		if err := m.beforeSQLiteSwap(ctx); err != nil {
			return fmt.Errorf("prepare sqlite swap: %w", err)
		}
	}
	if m.afterSQLiteSwap != nil {
		defer func() { _ = m.afterSQLiteSwap(ctx) }()
	}

	dbParent := filepath.Dir(m.dbPath)
	if err := os.MkdirAll(dbParent, 0o750); err != nil {
		return fmt.Errorf("ensure db parent dir: %w", err)
	}

	dbFiles := []struct {
		live    string
		backup  string
		existed bool
	}{
		{live: m.dbPath, backup: filepath.Join(rollbackDir, "db.bak")},
		{live: m.dbPath + "-wal", backup: filepath.Join(rollbackDir, "db-wal.bak")},
		{live: m.dbPath + "-shm", backup: filepath.Join(rollbackDir, "db-shm.bak")},
	}

	for i := range dbFiles {
		if _, err := os.Stat(dbFiles[i].live); err == nil {
			if err := moveFile(dbFiles[i].live, dbFiles[i].backup); err != nil {
				for j := i - 1; j >= 0; j-- {
					if dbFiles[j].existed {
						_ = moveFile(dbFiles[j].backup, dbFiles[j].live)
					}
				}
				return fmt.Errorf("move live sqlite file aside: %w", err)
			}
			dbFiles[i].existed = true
		}
	}

	rollbackDB := func() {
		_ = os.Remove(m.dbPath)
		_ = os.Remove(m.dbPath + "-wal")
		_ = os.Remove(m.dbPath + "-shm")
		for _, f := range dbFiles {
			if f.existed {
				_ = moveFile(f.backup, f.live)
			}
		}
	}

	if err := moveFile(stagedDBPath, m.dbPath); err != nil {
		rollbackDB()
		return fmt.Errorf("install restored sqlite file: %w", err)
	}

	if m.mediaDir != "" {
		if err := m.swapMediaDir(stagedMediaDir, hasStagedMedia); err != nil {
			rollbackDB()
			return fmt.Errorf("swap media dir: %w", err)
		}
	}

	return nil
}

func (m *BackupManager) swapMediaDir(stagedMediaDir string, hasStagedMedia bool) error {
	rollbackBase, err := os.MkdirTemp(m.backupDir, ".simplecms-media-rollback-*")
	if err != nil {
		return fmt.Errorf("create media rollback dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(rollbackBase) }()

	rollbackMediaDir := filepath.Join(rollbackBase, "media")
	hadLiveMedia := false
	if info, err := os.Stat(m.mediaDir); err == nil && info.IsDir() {
		if err := moveDir(m.mediaDir, rollbackMediaDir); err != nil {
			return fmt.Errorf("move live media aside: %w", err)
		}
		hadLiveMedia = true
	}

	if hasStagedMedia {
		if err := moveDir(stagedMediaDir, m.mediaDir); err != nil {
			if hadLiveMedia {
				_ = moveDir(rollbackMediaDir, m.mediaDir)
			}
			return fmt.Errorf("install restored media dir: %w", err)
		}
	} else {
		if err := os.MkdirAll(m.mediaDir, 0o750); err != nil {
			if hadLiveMedia {
				_ = moveDir(rollbackMediaDir, m.mediaDir)
			}
			return fmt.Errorf("recreate empty media dir: %w", err)
		}
	}
	return nil
}

func (m *BackupManager) effectiveRetentionCount(ctx context.Context) int {
	raw, err := m.settings.Get(ctx, SettingBackupRetentionCount)
	if err != nil || strings.TrimSpace(raw) == "" {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		if m.readIntSetting(ctx, SettingBackupScheduleHours) > 0 {
			return 1
		}
		return 0
	}
	if n == 0 {
		return 0
	}
	if n < 0 {
		if m.readIntSetting(ctx, SettingBackupScheduleHours) > 0 {
			return 1
		}
		return 0
	}
	return n
}

func (m *BackupManager) readIntSetting(ctx context.Context, key string) int {
	if m.settings == nil {
		return 0
	}
	raw, err := m.settings.Get(ctx, key)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0
	}
	return n
}

func (m *BackupManager) setBackupStatus(ctx context.Context, status string, at time.Time, errMsg string) {
	if m.settings == nil {
		return
	}
	_ = m.settings.SetMany(ctx, map[string]string{
		SettingBackupLastStatus: status,
		SettingBackupLastAt:     at.UTC().Format(time.RFC3339),
		SettingBackupLastError:  errMsg,
	})
}

func (m *BackupManager) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
	if m.audit == nil {
		return
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	_ = m.audit.Record(ctx, &domain.AuditEntry{
		Actor:     actor,
		Action:    action,
		Target:    target,
		Status:    status,
		Detail:    detail,
		CreatedAt: m.now().UTC(),
	})
}

func defaultExcludedItems() []string {
	return []string{
		"plaintext signing secrets (session_secret, user_session_secret, csrf_secret, challenge_secret, analytics_salt)",
		"active sessions (sessions, user_sessions)",
		"auth challenges (auth_challenges)",
		"OAuth states (oauth_states)",
		".env",
		"SIMPLECMS_SECRET",
	}
}

func listSQLiteTables(ctx context.Context, dbPath string) ([]string, error) {
	snap, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = snap.Close() }()

	rows, err := snap.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tables, nil
}

func verifySQLiteHeaderAndIntegrity(ctx context.Context, dbPath string) error {
	// #nosec G304 -- dbPath is the staged snapshot path contained within the restore staging directory.
	f, err := os.Open(dbPath)
	if err != nil {
		return fmt.Errorf("%w: open staged sqlite db: %v", domain.ErrValidation, err)
	}
	hdr := make([]byte, 16)
	_, err = io.ReadFull(f, hdr)
	_ = f.Close()
	if err != nil || string(hdr) != "SQLite format 3\x00" {
		return fmt.Errorf("%w: staged database is not a valid SQLite file", domain.ErrValidation)
	}

	snap, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("%w: open staged sqlite db for integrity check: %v", domain.ErrValidation, err)
	}
	defer func() { _ = snap.Close() }()

	rows, err := snap.QueryContext(ctx, `PRAGMA integrity_check;`)
	if err != nil {
		return fmt.Errorf("%w: sqlite integrity_check failed: %v", domain.ErrValidation, err)
	}
	defer func() { _ = rows.Close() }()

	var results []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return fmt.Errorf("%w: scan integrity_check result: %v", domain.ErrValidation, err)
		}
		results = append(results, strings.TrimSpace(line))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: iterate integrity_check result: %v", domain.ErrValidation, err)
	}
	if len(results) != 1 || !strings.EqualFold(results[0], "ok") {
		return fmt.Errorf("%w: sqlite integrity_check failed: %s", domain.ErrValidation, strings.Join(results, "; "))
	}
	return snap.Close()
}

func readBackupManifest(stageDir string) (*BackupManifest, bool, error) {
	manifestPath, err := containedJoin(stageDir, BackupManifestName)
	if err != nil {
		return nil, false, fmt.Errorf("%w: invalid manifest path", domain.ErrValidation)
	}
	info, err := os.Lstat(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("%w: stat manifest: %v", domain.ErrValidation, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxManifestSizeBytes {
		return nil, false, fmt.Errorf("%w: invalid manifest file", domain.ErrValidation)
	}
	// #nosec G304 -- manifestPath is validated via containedJoin(stageDir, BackupManifestName) and regular-file/size checks.
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, false, fmt.Errorf("%w: read manifest: %v", domain.ErrValidation, err)
	}
	var m BackupManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false, fmt.Errorf("%w: parse manifest: %v", domain.ErrValidation, err)
	}
	return &m, true, nil
}

func validateArchiveEntryPath(raw string, isDir bool) (string, error) {
	if raw == "" || strings.ContainsRune(raw, '\x00') {
		return "", fmt.Errorf("%w: invalid empty or null archive entry path", domain.ErrValidation)
	}
	if strings.ContainsRune(raw, '\\') {
		return "", fmt.Errorf("%w: archive entry contains backslash: %q", domain.ErrValidation, raw)
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("%w: archive entry uses absolute path: %q", domain.ErrValidation, raw)
	}
	if len(raw) >= 2 && isASCIIAlpha(raw[0]) && raw[1] == ':' {
		return "", fmt.Errorf("%w: archive entry uses drive letter: %q", domain.ErrValidation, raw)
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return "", fmt.Errorf("%w: archive entry contains control character: %q", domain.ErrValidation, raw)
		}
	}

	trimmed := raw
	if isDir {
		trimmed = strings.TrimSuffix(trimmed, "/")
		if trimmed == "" {
			return "", fmt.Errorf("%w: invalid directory entry %q", domain.ErrValidation, raw)
		}
	} else if strings.HasSuffix(trimmed, "/") {
		return "", fmt.Errorf("%w: file entry has trailing slash: %q", domain.ErrValidation, raw)
	}

	parts := strings.Split(trimmed, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: archive entry contains invalid segment: %q", domain.ErrValidation, raw)
		}
	}
	return strings.Join(parts, "/"), nil
}

func isSafeBackupID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	if strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") || strings.ContainsRune(id, '\x00') {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !isASCIIAlphaNum(c) && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func containedJoin(baseDir, name string) (string, error) {
	if name == "" || name == "." || name == ".." {
		return "", domain.ErrValidation
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, '\x00') || strings.Contains(name, "..") {
		return "", domain.ErrValidation
	}
	if filepath.Base(name) != name {
		return "", domain.ErrValidation
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	absFull, err := filepath.Abs(filepath.Join(absBase, name))
	if err != nil {
		return "", err
	}
	if !isPathWithinDir(absBase, absFull) {
		return "", domain.ErrValidation
	}
	return absFull, nil
}

func isPathWithinDir(absBase, absTarget string) bool {
	base := filepath.Clean(absBase)
	target := filepath.Clean(absTarget)
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		base = strings.ToLower(base)
		target = strings.ToLower(target)
	}
	if !strings.HasSuffix(base, sep) {
		base += sep
	}
	return strings.HasPrefix(target, base)
}

func ensureContainedRegularFile(baseDir, fullPath string) error {
	info, err := os.Lstat(fullPath)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return domain.ErrNotFound
	}
	return verifyRealPathContainment(baseDir, fullPath)
}

func verifyRealPathContainment(baseDir, fullPath string) error {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return err
	}
	realFull, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		return err
	}
	if !isPathWithinDir(realBase, realFull) {
		return domain.ErrNotFound
	}
	return nil
}

func sha256File(path string) (string, error) {
	// #nosec G304 -- internal helper called only with containment-checked backup and staged paths.
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var backupSecretEnvVars = []string{
	"SIMPLECMS_SECRET",
	"SIMPLECMS_DB_PASSWORD",
	"SIMPLECMS_METRICS_TOKEN",
	"SIMPLECMS_SMTP_PASS",
	"SIMPLECMS_TURNSTILE_SECRET",
}

func sanitizeBackupError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for _, envKey := range backupSecretEnvVars {
		secret := os.Getenv(envKey)
		if secret == "" {
			continue
		}
		for _, variant := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			if variant != "" {
				msg = strings.ReplaceAll(msg, variant, "[REDACTED]")
			}
		}
	}
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.ReplaceAll(msg, "\t", " ")
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > maxBackupErrorMsgLen {
		msg = msg[:maxBackupErrorMsgLen]
	}
	return msg
}

func sanitizeEngineName(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if isASCIIAlphaNum(c) || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func parseBackupTimestamp(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, raw)
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// #nosec G304 -- internal helper called only with containment-checked backup, db, and rollback paths.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	info, err := in.Stat()
	if err != nil {
		_ = in.Close()
		return err
	}
	// #nosec G304 -- internal helper called only with containment-checked backup, db, and rollback paths.
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		_ = in.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = in.Close()
		_ = os.Remove(dst)
		return err
	}
	_ = in.Close()
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

func moveDir(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyDir(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o750); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if info.IsDir() {
			if err := copyDir(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		// #nosec G304 -- internal helper copying regular non-symlink entries within staged/media directories.
		in, err := os.Open(srcPath)
		if err != nil {
			return err
		}
		// #nosec G304 -- internal helper writing regular files within staged/media directories.
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			_ = in.Close()
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			_ = in.Close()
			return err
		}
		_ = in.Close()
		if err := out.Close(); err != nil {
			return err
		}
	}
	return nil
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isASCIIAlphaNum(c byte) bool {
	return isASCIIAlpha(c) || (c >= '0' && c <= '9')
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
