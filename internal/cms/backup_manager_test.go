package cms

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

var _ DBExporter = (*database.BackupExporter)(nil)

type memBackupRecordRepo struct {
	mu      sync.Mutex
	records map[string]domain.BackupRecord
}

func newMemBackupRecordRepo() *memBackupRecordRepo {
	return &memBackupRecordRepo{records: make(map[string]domain.BackupRecord)}
}

func (r *memBackupRecordRepo) Create(_ context.Context, rec *domain.BackupRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records[rec.ID] = *rec
	return nil
}

func (r *memBackupRecordRepo) Get(_ context.Context, id string) (*domain.BackupRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := rec
	return &cp, nil
}

func (r *memBackupRecordRepo) List(_ context.Context) ([]domain.BackupRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.BackupRecord, 0, len(r.records))
	for _, rec := range r.records {
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (r *memBackupRecordRepo) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.records[id]; !ok {
		return domain.ErrNotFound
	}
	delete(r.records, id)
	return nil
}

type memSettingsRepo struct {
	mu     sync.Mutex
	values map[string]string
}

func newMemSettingsRepo() *memSettingsRepo {
	return &memSettingsRepo{values: make(map[string]string)}
}

func (s *memSettingsRepo) Get(_ context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[key]
	if !ok {
		return "", domain.ErrNotFound
	}
	return v, nil
}

func (s *memSettingsRepo) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	return nil
}

func (s *memSettingsRepo) SetMany(_ context.Context, values map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range values {
		s.values[k] = v
	}
	return nil
}

func (s *memSettingsRepo) GetAll(_ context.Context) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make(map[string]string, len(s.values))
	for k, v := range s.values {
		cp[k] = v
	}
	return cp, nil
}

func (s *memSettingsRepo) IsInstalled(_ context.Context) (bool, error) {
	return true, nil
}

type memAuditRepo struct {
	mu      sync.Mutex
	entries []domain.AuditEntry
}

func newMemAuditRepo() *memAuditRepo {
	return &memAuditRepo{}
}

func (a *memAuditRepo) Record(_ context.Context, entry *domain.AuditEntry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := *entry
	cp.ID = int64(len(a.entries) + 1)
	a.entries = append(a.entries, cp)
	return nil
}

func (a *memAuditRepo) ListRecent(_ context.Context, limit int) ([]domain.AuditEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if limit <= 0 || limit >= len(a.entries) {
		out := make([]domain.AuditEntry, len(a.entries))
		copy(out, a.entries)
		return out, nil
	}
	out := make([]domain.AuditEntry, limit)
	copy(out, a.entries[len(a.entries)-limit:])
	return out, nil
}

type testBackupEnv struct {
	ctx       context.Context
	rootDir   string
	dbPath    string
	backupDir string
	mediaDir  string
	db        *sqlite.DB
	records   *memBackupRecordRepo
	settings  *memSettingsRepo
	audit     *memAuditRepo
	mgr       *BackupManager
	mediaSvc  *MediaService
	postSvc   *PostService
}

func newTestBackupEnv(t *testing.T) *testBackupEnv {
	t.Helper()
	ctx := context.Background()
	rootDir := t.TempDir()
	dbPath := filepath.Join(rootDir, "data", "simplecms.db")
	backupDir := filepath.Join(rootDir, "backups")
	mediaDir := filepath.Join(rootDir, "media")

	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Migrate(ctx); err != nil {
		_ = db.Close()
		t.Fatalf("migrate sqlite: %v", err)
	}

	mediaSvc, err := NewMediaService(sqlite.NewMediaRepo(db), mediaDir)
	if err != nil {
		_ = db.Close()
		t.Fatalf("new media service: %v", err)
	}
	postSvc := NewPostService(sqlite.NewPostRepo(db), nil)

	env := &testBackupEnv{
		ctx:       ctx,
		rootDir:   rootDir,
		dbPath:    dbPath,
		backupDir: backupDir,
		mediaDir:  mediaDir,
		db:        db,
		records:   newMemBackupRecordRepo(),
		settings:  newMemSettingsRepo(),
		audit:     newMemAuditRepo(),
		mediaSvc:  mediaSvc,
		postSvc:   postSvc,
	}
	t.Cleanup(func() {
		if env.db != nil {
			_ = env.db.Close()
		}
	})

	mgr, err := NewBackupManager(BackupManagerConfig{
		BackupDir:   backupDir,
		MediaDir:    mediaDir,
		DBPath:      dbPath,
		BackupStore: db,
		Records:     env.records,
		Posts:       sqlite.NewPostRepo(db),
		Media:       sqlite.NewMediaRepo(db),
		Settings:    env.settings,
		Audit:       env.audit,
		BeforeSQLiteSwap: func(_ context.Context) error {
			err := env.db.Close()
			env.db = nil
			return err
		},
		AfterSQLiteSwap: func(ctx context.Context) error {
			reopened, err := sqlite.Open(ctx, dbPath)
			if err != nil {
				return err
			}
			env.db = reopened
			env.mgr.backupStore = reopened
			env.mgr.posts = sqlite.NewPostRepo(reopened)
			env.mgr.media = sqlite.NewMediaRepo(reopened)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("new backup manager: %v", err)
	}
	env.mgr = mgr
	return env
}

func uploadSamplePNG(t *testing.T, ctx context.Context, svc *MediaService, name string) *domain.Media {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	m, err := svc.Upload(ctx, name, &buf, false)
	if err != nil {
		t.Fatalf("upload media: %v", err)
	}
	return m
}

func writeZipAndRecord(t *testing.T, env *testBackupEnv, id string, build func(zw *zip.Writer) error) *domain.BackupRecord {
	t.Helper()
	filename := id + ".zip"
	fullPath := filepath.Join(env.backupDir, filename)
	f, err := os.Create(fullPath)
	if err != nil {
		t.Fatalf("create test zip: %v", err)
	}
	zw := zip.NewWriter(f)
	if err := build(zw); err != nil {
		_ = zw.Close()
		_ = f.Close()
		t.Fatalf("build test zip: %v", err)
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		t.Fatalf("close test zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close test zip file: %v", err)
	}
	sha, err := sha256File(fullPath)
	if err != nil {
		t.Fatalf("hash test zip: %v", err)
	}
	info, _ := os.Stat(fullPath)
	rec := &domain.BackupRecord{
		ID:        id,
		Filename:  filename,
		Engine:    "sqlite",
		SizeBytes: info.Size(),
		SHA256:    sha,
		Status:    BackupStatusOK,
		CreatedAt: time.Now().UTC(),
	}
	if err := env.records.Create(env.ctx, rec); err != nil {
		t.Fatalf("record test zip: %v", err)
	}
	return rec
}

func TestBackupManagerCreateListDownloadDeleteAndContainment(t *testing.T) {
	env := newTestBackupEnv(t)

	if err := env.postSvc.Create(env.ctx, &domain.Post{
		Title:  "Backup Alpha",
		BodyMD: "Hello backup",
		Status: domain.PostStatusPublished,
	}); err != nil {
		t.Fatalf("create post: %v", err)
	}
	mediaItem := uploadSamplePNG(t, env.ctx, env.mediaSvc, "pixel.png")

	rec, err := env.mgr.CreateBackup(env.ctx, "admin")
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	if rec.Status != BackupStatusOK || rec.Engine != "sqlite" || rec.SizeBytes <= 0 || len(rec.SHA256) != 64 {
		t.Fatalf("unexpected backup record: %+v", rec)
	}

	// Verify status settings updated.
	if st, _ := env.settings.Get(env.ctx, SettingBackupLastStatus); st != BackupStatusOK {
		t.Fatalf("expected backup_last_status=ok, got %q", st)
	}
	if lastAt, _ := env.settings.Get(env.ctx, SettingBackupLastAt); lastAt == "" {
		t.Fatal("expected backup_last_at to be populated")
	}

	// List returns the backup.
	list, err := env.mgr.ListBackups(env.ctx)
	if err != nil || len(list) != 1 || list[0].ID != rec.ID {
		t.Fatalf("unexpected list result: %+v err=%v", list, err)
	}

	// Resolve valid download path.
	fullPath, dlName, err := env.mgr.ResolveDownloadPath(env.ctx, rec.ID)
	if err != nil {
		t.Fatalf("resolve download path: %v", err)
	}
	if dlName != rec.Filename || !isPathWithinDir(env.backupDir, fullPath) {
		t.Fatalf("unexpected resolved download: full=%q name=%q", fullPath, dlName)
	}

	// Inspect manifest inside the created zip.
	zr, err := zip.OpenReader(fullPath)
	if err != nil {
		t.Fatalf("open backup zip: %v", err)
	}
	var manifest BackupManifest
	var foundManifest, foundDB, foundMedia bool
	for _, f := range zr.File {
		switch f.Name {
		case BackupManifestName:
			rc, _ := f.Open()
			err = json.NewDecoder(rc).Decode(&manifest)
			_ = rc.Close()
			if err != nil {
				_ = zr.Close()
				t.Fatalf("decode manifest: %v", err)
			}
			foundManifest = true
		case SQLiteBackupDBName:
			foundDB = true
		case "media/" + mediaItem.StoredName:
			foundMedia = true
		}
	}
	_ = zr.Close()
	if !foundManifest || !foundDB || !foundMedia {
		t.Fatalf("missing archive entries: manifest=%v db=%v media=%v", foundManifest, foundDB, foundMedia)
	}
	if manifest.ID != rec.ID || manifest.Engine != "sqlite" || manifest.MediaCount != 1 || len(manifest.SHA256DB) != 64 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	if !strings.Contains(manifest.Notes, "_enc") {
		t.Fatalf("expected manifest notes to mention encrypted *_enc columns, got %q", manifest.Notes)
	}

	// Reject traversal & unknown IDs.
	for _, badID := range []string{"", "../secret", "..\\secret", "foo/bar", "foo\\bar", "unknown-id", "a\x00b"} {
		if _, _, err := env.mgr.ResolveDownloadPath(env.ctx, badID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for bad id %q, got %v", badID, err)
		}
	}

	// Reject poisoned DB record with traversal filename.
	if err := env.records.Create(env.ctx, &domain.BackupRecord{
		ID:       "evil-rec",
		Filename: "../../secret.zip",
		Engine:   "sqlite",
		Status:   BackupStatusOK,
	}); err != nil {
		t.Fatalf("insert evil record: %v", err)
	}
	if _, _, err := env.mgr.ResolveDownloadPath(env.ctx, "evil-rec"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for poisoned traversal filename, got %v", err)
	}

	// Reject symlink inside backupDir escaping outside.
	if runtime.GOOS != "windows" {
		outside := filepath.Join(env.rootDir, "outside.zip")
		_ = os.WriteFile(outside, []byte("secret"), 0o600)
		linkPath := filepath.Join(env.backupDir, "link.zip")
		if err := os.Symlink(outside, linkPath); err == nil {
			_ = env.records.Create(env.ctx, &domain.BackupRecord{
				ID:       "sym-rec",
				Filename: "link.zip",
				Engine:   "sqlite",
				Status:   BackupStatusOK,
			})
			if _, _, err := env.mgr.ResolveDownloadPath(env.ctx, "sym-rec"); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("expected ErrNotFound for escaping symlink, got %v", err)
			}
		}
	}

	// Delete removes both file on disk and DB record.
	if err := env.mgr.DeleteBackup(env.ctx, rec.ID, "admin"); err != nil {
		t.Fatalf("delete backup: %v", err)
	}
	if _, err := os.Stat(fullPath); !os.IsNotExist(err) {
		t.Fatalf("expected archive file removed on delete, err=%v", err)
	}
	if _, err := env.records.Get(env.ctx, rec.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected DB record removed on delete, err=%v", err)
	}
}

func TestBackupScrubbingSecretsAndPhase11Tables(t *testing.T) {
	env := newTestBackupEnv(t)

	// Create Phase 11 transient and encrypted-secret tables directly to verify scrubbing contract.
	stmts := []string{
		`INSERT INTO settings (key, value) VALUES ('session_secret', 'plain-session'), ('user_session_secret', 'plain-user'), ('csrf_secret', 'plain-csrf'), ('challenge_secret', 'plain-challenge'), ('analytics_salt', 'plain-salt'), ('site_title', 'KeepMe')
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		`INSERT INTO users (username, password_hash, role) VALUES ('tester', 'hash', 'admin')`,
		`INSERT INTO sessions (id, user_id, csrf_token, expires_at) VALUES ('sess-1', 1, 'csrf-1', datetime('now', '+1 hour'))`,
		`CREATE TABLE IF NOT EXISTS user_sessions (id TEXT PRIMARY KEY, user_id INTEGER)`,
		`INSERT INTO user_sessions (id, user_id) VALUES ('usess-1', 1)`,
		`CREATE TABLE IF NOT EXISTS auth_challenges (id TEXT PRIMARY KEY, user_id INTEGER)`,
		`INSERT INTO auth_challenges (id, user_id) VALUES ('ch-1', 1)`,
		`CREATE TABLE IF NOT EXISTS oauth_states (state TEXT PRIMARY KEY, provider TEXT)`,
		`INSERT INTO oauth_states (state, provider) VALUES ('st-1', 'github')`,
		`CREATE TABLE IF NOT EXISTS user_totp (user_id INTEGER PRIMARY KEY, secret_enc TEXT NOT NULL)`,
		`INSERT INTO user_totp (user_id, secret_enc) VALUES (1, 'v1:encrypted-totp-value')`,
		`CREATE TABLE IF NOT EXISTS oauth_providers (id TEXT PRIMARY KEY, client_secret_enc TEXT NOT NULL)`,
		`INSERT INTO oauth_providers (id, client_secret_enc) VALUES ('github', 'v1:encrypted-oauth-secret')`,
	}
	for _, stmt := range stmts {
		if _, err := env.db.SQL().ExecContext(env.ctx, stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	rec, err := env.mgr.CreateBackup(env.ctx, "admin")
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	zipPath, _, err := env.mgr.ResolveDownloadPath(env.ctx, rec.ID)
	if err != nil {
		t.Fatalf("resolve backup: %v", err)
	}

	extractDir := t.TempDir()
	if err := env.mgr.extractArchiveSafe(zipPath, extractDir); err != nil {
		t.Fatalf("extract backup: %v", err)
	}

	snap, err := sql.Open("sqlite", filepath.Join(extractDir, SQLiteBackupDBName))
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer func() { _ = snap.Close() }()

	var secretCount int
	if err := snap.QueryRowContext(env.ctx, `SELECT COUNT(*) FROM settings WHERE key IN ('session_secret', 'user_session_secret', 'csrf_secret', 'challenge_secret', 'analytics_salt')`).Scan(&secretCount); err != nil {
		t.Fatalf("query scrubbed settings: %v", err)
	}
	if secretCount != 0 {
		t.Fatalf("expected 0 plaintext secrets in snapshot, got %d", secretCount)
	}
	if !strings.Contains(strings.Join(defaultExcludedItems(), ","), "challenge_secret") {
		t.Fatal("expected defaultExcludedItems to document challenge_secret")
	}

	for _, tbl := range []string{"sessions", "user_sessions", "auth_challenges", "oauth_states"} {
		var cnt int
		if err := snap.QueryRowContext(env.ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tbl)).Scan(&cnt); err != nil {
			t.Fatalf("query %s: %v", tbl, err)
		}
		if cnt != 0 {
			t.Fatalf("expected %s to be scrubbed (0 rows), got %d", tbl, cnt)
		}
	}

	var totpEnc, oauthEnc, title string
	if err := snap.QueryRowContext(env.ctx, `SELECT secret_enc FROM user_totp WHERE user_id = 1`).Scan(&totpEnc); err != nil {
		t.Fatalf("read preserved totp secret_enc: %v", err)
	}
	if totpEnc != "v1:encrypted-totp-value" {
		t.Fatalf("expected encrypted totp secret preserved, got %q", totpEnc)
	}
	if err := snap.QueryRowContext(env.ctx, `SELECT client_secret_enc FROM oauth_providers WHERE id = 'github'`).Scan(&oauthEnc); err != nil {
		t.Fatalf("read preserved oauth client_secret_enc: %v", err)
	}
	if oauthEnc != "v1:encrypted-oauth-secret" {
		t.Fatalf("expected encrypted oauth secret preserved, got %q", oauthEnc)
	}
	if err := snap.QueryRowContext(env.ctx, `SELECT value FROM settings WHERE key = 'site_title'`).Scan(&title); err != nil {
		t.Fatalf("read site_title: %v", err)
	}
	if title != "KeepMe" {
		t.Fatalf("expected site_title preserved, got %q", title)
	}
}

func TestBackupManagerRetentionPruning(t *testing.T) {
	env := newTestBackupEnv(t)

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		i := i
		env.mgr.now = func() time.Time { return base.Add(time.Duration(i) * time.Hour) }
		if _, err := env.mgr.CreateBackup(env.ctx, "admin"); err != nil {
			t.Fatalf("create backup %d: %v", i, err)
		}
	}

	// Add a failed record that should NOT count against retention pruning of "ok" backups.
	if err := env.records.Create(env.ctx, &domain.BackupRecord{
		ID:        "failed-1",
		Engine:    "sqlite",
		Status:    BackupStatusFailed,
		ErrorMsg:  "transient error",
		CreatedAt: base.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("create failed record: %v", err)
	}

	// keepCount=0 skips pruning.
	if pruned, err := env.mgr.Prune(env.ctx, 0); err != nil || pruned != 0 {
		t.Fatalf("expected keepCount=0 to skip pruning, got pruned=%d err=%v", pruned, err)
	}

	// keepCount=2 keeps 2 newest "ok" backups.
	pruned, err := env.mgr.Prune(env.ctx, 2)
	if err != nil {
		t.Fatalf("prune(2): %v", err)
	}
	if pruned != 2 {
		t.Fatalf("expected 2 backups pruned, got %d", pruned)
	}
	remaining, err := env.mgr.ListBackups(env.ctx)
	if err != nil {
		t.Fatalf("list remaining: %v", err)
	}
	okCount := 0
	for _, r := range remaining {
		if r.Status == BackupStatusOK {
			okCount++
		}
	}
	if okCount != 2 {
		t.Fatalf("expected 2 ok backups remaining, got %d", okCount)
	}
}

func TestBackupManagerRejectsMaliciousArchives(t *testing.T) {
	env := newTestBackupEnv(t)

	cases := []struct {
		name  string
		build func(zw *zip.Writer) error
	}{
		{
			name: "zip-slip-dotdot",
			build: func(zw *zip.Writer) error {
				w, err := zw.Create("../../evil.txt")
				if err != nil {
					return err
				}
				_, err = io.WriteString(w, "pwn")
				return err
			},
		},
		{
			name: "backslash-traversal",
			build: func(zw *zip.Writer) error {
				w, err := zw.Create(`..\\evil.txt`)
				if err != nil {
					return err
				}
				_, err = io.WriteString(w, "pwn")
				return err
			},
		},
		{
			name: "absolute-path",
			build: func(zw *zip.Writer) error {
				w, err := zw.Create("/etc/passwd")
				if err != nil {
					return err
				}
				_, err = io.WriteString(w, "root:x:0:0")
				return err
			},
		},
		{
			name: "drive-letter",
			build: func(zw *zip.Writer) error {
				w, err := zw.Create("C:/evil.txt")
				if err != nil {
					return err
				}
				_, err = io.WriteString(w, "pwn")
				return err
			},
		},
		{
			name: "symlink-entry",
			build: func(zw *zip.Writer) error {
				hdr := &zip.FileHeader{Name: "link.txt", Method: zip.Store}
				hdr.SetMode(os.ModeSymlink | 0o777)
				w, err := zw.CreateHeader(hdr)
				if err != nil {
					return err
				}
				_, err = io.WriteString(w, "/etc/passwd")
				return err
			},
		},
		{
			name: "corrupt-sqlite-db",
			build: func(zw *zip.Writer) error {
				w, err := zw.Create(SQLiteBackupDBName)
				if err != nil {
					return err
				}
				_, err = io.WriteString(w, "not a sqlite database")
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := writeZipAndRecord(t, env, "bad-"+tc.name, tc.build)
			err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin")
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("expected ErrValidation for %s, got %v", tc.name, err)
			}
		})
	}

	t.Run("zip-bomb-byte-cap", func(t *testing.T) {
		origMax := env.mgr.maxRestoreBytes
		env.mgr.maxRestoreBytes = 1024 // 1 KiB cap for test
		defer func() { env.mgr.maxRestoreBytes = origMax }()

		rec := writeZipAndRecord(t, env, "bomb-bytes", func(zw *zip.Writer) error {
			w, err := zw.Create(SQLiteBackupDBName)
			if err != nil {
				return err
			}
			_, err = w.Write(bytes.Repeat([]byte("A"), 4096))
			return err
		})
		if err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin"); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("expected ErrValidation for zip bomb exceeding byte cap, got %v", err)
		}
	})

	t.Run("zip-bomb-file-cap", func(t *testing.T) {
		origMax := env.mgr.maxRestoreFiles
		env.mgr.maxRestoreFiles = 3
		defer func() { env.mgr.maxRestoreFiles = origMax }()

		rec := writeZipAndRecord(t, env, "bomb-files", func(zw *zip.Writer) error {
			for i := 0; i < 5; i++ {
				w, err := zw.Create(fmt.Sprintf("f%d.txt", i))
				if err != nil {
					return err
				}
				_, _ = io.WriteString(w, "x")
			}
			return nil
		})
		if err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin"); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("expected ErrValidation for archive exceeding file cap, got %v", err)
		}
	})

	t.Run("corrupt-non-zip", func(t *testing.T) {
		badPath := filepath.Join(env.backupDir, "not-a-zip.zip")
		if err := os.WriteFile(badPath, []byte("definitely not a zip file"), 0o600); err != nil {
			t.Fatalf("write corrupt file: %v", err)
		}
		sha, _ := sha256File(badPath)
		rec := &domain.BackupRecord{
			ID:       "corrupt-zip",
			Filename: "not-a-zip.zip",
			Engine:   "sqlite",
			SHA256:   sha,
			Status:   BackupStatusOK,
		}
		_ = env.records.Create(env.ctx, rec)
		if err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin"); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("expected ErrValidation for corrupt zip, got %v", err)
		}
	})

	t.Run("sha256-mismatch", func(t *testing.T) {
		rec := writeZipAndRecord(t, env, "tampered", func(zw *zip.Writer) error {
			w, err := zw.Create("a.txt")
			if err != nil {
				return err
			}
			_, err = io.WriteString(w, "original")
			return err
		})
		// Tamper with recorded hash to simulate modified archive.
		rec.SHA256 = hex.EncodeToString(sha256.New().Sum(nil))
		_ = env.records.Create(env.ctx, rec)
		if err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin"); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("expected ErrValidation for SHA-256 mismatch, got %v", err)
		}
	})

	t.Run("missing-sha256", func(t *testing.T) {
		rec := writeZipAndRecord(t, env, "missing-sha", func(zw *zip.Writer) error {
			w, err := zw.Create("a.txt")
			if err != nil {
				return err
			}
			_, err = io.WriteString(w, "original")
			return err
		})
		rec.SHA256 = ""
		_ = env.records.Create(env.ctx, rec)
		if err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin"); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("expected ErrValidation for missing SHA-256, got %v", err)
		}
	})
}

func TestBackupManagerSQLiteRestoreRoundTrip(t *testing.T) {
	env := newTestBackupEnv(t)

	if err := env.postSvc.Create(env.ctx, &domain.Post{
		Title:  "Original Post",
		BodyMD: "Original body",
		Status: domain.PostStatusPublished,
	}); err != nil {
		t.Fatalf("create original post: %v", err)
	}
	origMedia := uploadSamplePNG(t, env.ctx, env.mediaSvc, "orig.png")

	rec, err := env.mgr.CreateBackup(env.ctx, "admin")
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}

	// Mutate DB and media after the backup.
	if err := env.postSvc.Create(env.ctx, &domain.Post{
		Title:  "Post After Backup",
		BodyMD: "Should disappear after restore",
		Status: domain.PostStatusPublished,
	}); err != nil {
		t.Fatalf("create post after backup: %v", err)
	}
	afterMedia := uploadSamplePNG(t, env.ctx, env.mediaSvc, "after.png")
	_ = os.Remove(filepath.Join(env.mediaDir, origMedia.StoredName))

	if err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin"); err != nil {
		t.Fatalf("restore backup: %v", err)
	}

	// Verify restored DB contains only original post.
	posts, err := sqlite.NewPostRepo(env.db).List(env.ctx, domain.PostFilter{})
	if err != nil {
		t.Fatalf("list posts after restore: %v", err)
	}
	if len(posts) != 1 || posts[0].Title != "Original Post" {
		t.Fatalf("expected only Original Post after restore, got %+v", posts)
	}

	// Verify media restored cleanly (original present, post-backup removed).
	if _, err := os.Stat(filepath.Join(env.mediaDir, origMedia.StoredName)); err != nil {
		t.Fatalf("expected original media restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.mediaDir, afterMedia.StoredName)); !os.IsNotExist(err) {
		t.Fatalf("expected post-backup media removed on restore, err=%v", err)
	}

	// Verify a pre-restore safety snapshot zip was created on disk in backupDir.
	entries, err := os.ReadDir(env.backupDir)
	if err != nil {
		t.Fatalf("read backup dir: %v", err)
	}
	zipCount := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".zip") {
			zipCount++
		}
	}
	if zipCount < 2 {
		t.Fatalf("expected original + pre-restore safety backup zips on disk, got %d", zipCount)
	}
}

type fakeDBExporter struct {
	engine   string
	exported []byte
	restored []byte
}

func (f *fakeDBExporter) Engine() string { return f.engine }

func (f *fakeDBExporter) ExportBackup(_ context.Context, destPath string) error {
	return os.WriteFile(destPath, f.exported, 0o600)
}

func (f *fakeDBExporter) RestoreBackup(_ context.Context, srcPath string) error {
	b, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	f.restored = b
	return nil
}

func TestBackupManagerCustomDBExporterRoundTrip(t *testing.T) {
	ctx := context.Background()
	rootDir := t.TempDir()
	exp := &fakeDBExporter{
		engine:   "postgres",
		exported: []byte("-- fake pg dump v1\n"),
	}
	records := newMemBackupRecordRepo()
	mgr, err := NewBackupManager(BackupManagerConfig{
		BackupDir:  filepath.Join(rootDir, "backups"),
		MediaDir:   filepath.Join(rootDir, "media"),
		Records:    records,
		Settings:   newMemSettingsRepo(),
		Audit:      newMemAuditRepo(),
		DBExporter: exp,
	})
	if err != nil {
		t.Fatalf("new backup manager: %v", err)
	}

	rec, err := mgr.CreateBackup(ctx, "admin")
	if err != nil {
		t.Fatalf("create postgres backup: %v", err)
	}
	if rec.Engine != "postgres" {
		t.Fatalf("expected engine=postgres, got %q", rec.Engine)
	}
	if err := mgr.RestoreBackup(ctx, rec.ID, "admin"); err != nil {
		t.Fatalf("restore postgres backup: %v", err)
	}
	if !bytes.Equal(exp.restored, exp.exported) {
		t.Fatalf("restored payload mismatch: got %q want %q", exp.restored, exp.exported)
	}
}

func TestBackupManagerConcurrencySerialization(t *testing.T) {
	env := newTestBackupEnv(t)

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			_, err := env.mgr.CreateBackup(env.ctx, fmt.Sprintf("worker-%d", n))
			if err != nil {
				errs <- err
			}
		}(i)
		go func() {
			defer wg.Done()
			if _, err := env.mgr.ListBackups(env.ctx); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent backup operation failed: %v", err)
	}

	list, err := env.mgr.ListBackups(env.ctx)
	if err != nil {
		t.Fatalf("list backups: %v", err)
	}
	if len(list) != workers {
		t.Fatalf("expected %d backups from concurrent creates, got %d", workers, len(list))
	}
}

func TestBackupManagerSchedulerAndErrorSanitization(t *testing.T) {
	env := newTestBackupEnv(t)
	now := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	env.mgr.now = func() time.Time { return now }

	// Disabled when backup_schedule_hours = 0.
	_ = env.settings.Set(env.ctx, SettingBackupScheduleHours, "0")
	if err := env.mgr.CheckAndRunScheduled(env.ctx); err != nil {
		t.Fatalf("disabled check failed: %v", err)
	}
	if list, _ := env.mgr.ListBackups(env.ctx); len(list) != 0 {
		t.Fatalf("expected 0 backups when schedule disabled, got %d", len(list))
	}

	// Enabled (24h) and ran recently -> skip.
	_ = env.settings.Set(env.ctx, SettingBackupScheduleHours, "24")
	_ = env.settings.Set(env.ctx, SettingBackupLastAt, now.Add(-2*time.Hour).Format(time.RFC3339))
	if err := env.mgr.CheckAndRunScheduled(env.ctx); err != nil {
		t.Fatalf("recent check failed: %v", err)
	}
	if list, _ := env.mgr.ListBackups(env.ctx); len(list) != 0 {
		t.Fatalf("expected 0 backups when run recently, got %d", len(list))
	}

	// Overdue -> runs backup.
	_ = env.settings.Set(env.ctx, SettingBackupLastAt, now.Add(-25*time.Hour).Format(time.RFC3339))
	if err := env.mgr.CheckAndRunScheduled(env.ctx); err != nil {
		t.Fatalf("overdue check failed: %v", err)
	}
	if list, _ := env.mgr.ListBackups(env.ctx); len(list) != 1 {
		t.Fatalf("expected 1 backup when overdue, got %d", len(list))
	}

	// RunScheduler honors ctx cancellation cleanly.
	ctx, cancel := context.WithCancel(env.ctx)
	cancel()
	if err := env.mgr.RunScheduler(ctx); err != nil {
		t.Fatalf("expected nil on cancelled scheduler context, got %v", err)
	}

	// Error sanitization strips all configured secrets (raw and URL-encoded) and newlines.
	envSecrets := map[string]string{
		"SIMPLECMS_SECRET":           "top-secret+value/1",
		"SIMPLECMS_DB_PASSWORD":      "db-pass+word/2",
		"SIMPLECMS_METRICS_TOKEN":    "metrics+tok/3",
		"SIMPLECMS_SMTP_PASS":        "smtp+pass/4",
		"SIMPLECMS_TURNSTILE_SECRET": "ts+secret/5",
	}
	var errParts []string
	for k, v := range envSecrets {
		t.Setenv(k, v)
		errParts = append(errParts, v, url.QueryEscape(v))
	}
	sanitized := sanitizeBackupError(errors.New("boom\n" + strings.Join(errParts, " ") + "\tend"))
	if strings.ContainsAny(sanitized, "\r\n\t") {
		t.Fatalf("error kept control whitespace: %q", sanitized)
	}
	for k, v := range envSecrets {
		if strings.Contains(sanitized, v) || strings.Contains(sanitized, url.QueryEscape(v)) {
			t.Fatalf("error leaked %s: %q", k, sanitized)
		}
	}
}

func TestBackupManagerSQLiteInPlaceLiveRestore(t *testing.T) {
	ctx := context.Background()
	rootDir := t.TempDir()
	dbPath := filepath.Join(rootDir, "data", "live.db")
	backupDir := filepath.Join(rootDir, "backups")
	mediaDir := filepath.Join(rootDir, "media")

	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}

	postRepo := sqlite.NewPostRepo(db)
	mediaRepo := sqlite.NewMediaRepo(db)
	settingsRepo := sqlite.NewSettingsRepo(db)
	postSvc := NewPostService(postRepo, nil)
	mediaSvc, err := NewMediaService(mediaRepo, mediaDir)
	if err != nil {
		t.Fatalf("new media service: %v", err)
	}
	records := newMemBackupRecordRepo()
	audit := newMemAuditRepo()

	// Intentionally omit BeforeSQLiteSwap / AfterSQLiteSwap to exercise live in-place restore.
	mgr, err := NewBackupManager(BackupManagerConfig{
		BackupDir:   backupDir,
		MediaDir:    mediaDir,
		DBPath:      dbPath,
		BackupStore: db,
		Records:     records,
		Posts:       postRepo,
		Media:       mediaRepo,
		Settings:    settingsRepo,
		Audit:       audit,
	})
	if err != nil {
		t.Fatalf("new backup manager: %v", err)
	}

	// Seed original post, media, setting, user, live session, and runtime secrets.
	if err := postSvc.Create(ctx, &domain.Post{
		Title:  "Live Original Post",
		BodyMD: "Original content",
		Status: domain.PostStatusPublished,
	}); err != nil {
		t.Fatalf("create original post: %v", err)
	}
	origMedia := uploadSamplePNG(t, ctx, mediaSvc, "live-orig.png")
	if err := settingsRepo.SetMany(ctx, map[string]string{
		"site_title":          "Original Site",
		"session_secret":      "live-session-secret",
		"user_session_secret": "live-user-secret",
		"csrf_secret":         "live-csrf-secret",
		"challenge_secret":    "live-challenge-secret",
		"analytics_salt":      "live-analytics-salt",
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `INSERT INTO users (username, password_hash, role) VALUES ('liveadmin', 'hash', 'admin')`); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `INSERT INTO sessions (id, user_id, csrf_token, expires_at) VALUES ('active-sess', 1, 'active-csrf', datetime('now', '+2 hour'))`); err != nil {
		t.Fatalf("seed live session: %v", err)
	}

	rec, err := mgr.CreateBackup(ctx, "liveadmin")
	if err != nil {
		t.Fatalf("create live backup: %v", err)
	}

	// Mutate posts, media, non-secret settings, and add a second active session after backup.
	if err := postSvc.Create(ctx, &domain.Post{
		Title:  "Post Created After Backup",
		BodyMD: "Must be rolled back",
		Status: domain.PostStatusPublished,
	}); err != nil {
		t.Fatalf("create post after backup: %v", err)
	}
	afterMedia := uploadSamplePNG(t, ctx, mediaSvc, "live-after.png")
	if err := settingsRepo.Set(ctx, "site_title", "Mutated Site"); err != nil {
		t.Fatalf("mutate site_title: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `INSERT INTO sessions (id, user_id, csrf_token, expires_at) VALUES ('new-active-sess', 1, 'new-csrf', datetime('now', '+2 hour'))`); err != nil {
		t.Fatalf("seed second live session: %v", err)
	}

	if err := mgr.RestoreBackup(ctx, rec.ID, "liveadmin"); err != nil {
		t.Fatalf("live in-place RestoreBackup failed: %v", err)
	}

	// Existing repo handles (copied *sql.DB) must remain usable and show restored state.
	posts, err := postRepo.List(ctx, domain.PostFilter{})
	if err != nil {
		t.Fatalf("list posts via existing repo: %v", err)
	}
	if len(posts) != 1 || posts[0].Title != "Live Original Post" {
		t.Fatalf("expected only Live Original Post after restore, got %+v", posts)
	}
	if got, _ := settingsRepo.Get(ctx, "site_title"); got != "Original Site" {
		t.Fatalf("expected site_title restored to 'Original Site', got %q", got)
	}

	// Runtime signing secrets must remain preserved untouched.
	for k, want := range map[string]string{
		"session_secret":      "live-session-secret",
		"user_session_secret": "live-user-secret",
		"csrf_secret":         "live-csrf-secret",
		"challenge_secret":    "live-challenge-secret",
		"analytics_salt":      "live-analytics-salt",
	} {
		got, err := settingsRepo.Get(ctx, k)
		if err != nil || got != want {
			t.Fatalf("expected secret %q preserved as %q, got %q (err=%v)", k, want, got, err)
		}
	}

	// Preserved runtime sessions table must still hold both active sessions.
	var sessCount int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&sessCount); err != nil {
		t.Fatalf("count live sessions: %v", err)
	}
	if sessCount != 2 {
		t.Fatalf("expected 2 preserved live sessions, got %d", sessCount)
	}

	// Media directory must be swapped cleanly.
	if _, err := os.Stat(filepath.Join(mediaDir, origMedia.StoredName)); err != nil {
		t.Fatalf("expected original media restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, afterMedia.StoredName)); !os.IsNotExist(err) {
		t.Fatalf("expected post-backup media removed on restore, err=%v", err)
	}
}

func TestRestoreSQLiteInPlacePrunesOrphanedSessions(t *testing.T) {
	ctx := context.Background()
	rootDir := t.TempDir()
	dbPath := filepath.Join(rootDir, "data", "live.db")
	backupDir := filepath.Join(rootDir, "backups")

	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}

	// Create backup snapshot with only user 1.
	if _, err := db.SQL().ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role) VALUES (1, 'alice', 'hash1', 'admin')`); err != nil {
		t.Fatalf("insert user 1: %v", err)
	}
	mgr, err := NewBackupManager(BackupManagerConfig{
		BackupDir:   backupDir,
		DBPath:      dbPath,
		BackupStore: db,
		Records:     newMemBackupRecordRepo(),
		Settings:    sqlite.NewSettingsRepo(db),
		Audit:       newMemAuditRepo(),
	})
	if err != nil {
		t.Fatalf("new backup manager: %v", err)
	}
	rec, err := mgr.CreateBackup(ctx, "alice")
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}

	// Add optional runtime tables and user 2 after backup.
	setupStmts := []string{
		`INSERT INTO users (id, username, password_hash, role) VALUES (2, 'bob', 'hash2', 'editor')`,
		`INSERT INTO sessions (id, user_id, csrf_token, expires_at) VALUES ('sess-alice', 1, 'csrf-a', datetime('now', '+1 hour'))`,
		`INSERT INTO sessions (id, user_id, csrf_token, expires_at) VALUES ('sess-bob', 2, 'csrf-b', datetime('now', '+1 hour'))`,
		`CREATE TABLE IF NOT EXISTS user_sessions (id TEXT PRIMARY KEY, user_id INTEGER)`,
		`INSERT INTO user_sessions (id, user_id) VALUES ('us-alice', 1), ('us-bob', 2)`,
		`CREATE TABLE IF NOT EXISTS auth_challenges (id TEXT PRIMARY KEY, user_id INTEGER)`,
		`INSERT INTO auth_challenges (id, user_id) VALUES ('ch-alice', 1), ('ch-bob', 2), ('ch-anon', NULL)`,
	}
	for _, stmt := range setupStmts {
		if _, err := db.SQL().ExecContext(ctx, stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	if err := mgr.RestoreBackup(ctx, rec.ID, "alice"); err != nil {
		t.Fatalf("restore backup: %v", err)
	}

	// User 1's runtime rows survive; user 2's orphaned rows are pruned; NULL user_id challenge survives.
	for _, tc := range []struct {
		query string
		want  int
	}{
		{`SELECT COUNT(*) FROM sessions`, 1},
		{`SELECT COUNT(*) FROM sessions WHERE id = 'sess-alice'`, 1},
		{`SELECT COUNT(*) FROM user_sessions`, 1},
		{`SELECT COUNT(*) FROM user_sessions WHERE id = 'us-alice'`, 1},
		{`SELECT COUNT(*) FROM auth_challenges`, 2},
		{`SELECT COUNT(*) FROM auth_challenges WHERE id = 'ch-bob'`, 0},
	} {
		var got int
		if err := db.SQL().QueryRowContext(ctx, tc.query).Scan(&got); err != nil {
			t.Fatalf("query %q: %v", tc.query, err)
		}
		if got != tc.want {
			t.Fatalf("query %q = %d, want %d", tc.query, got, tc.want)
		}
	}
}

func TestRestoreSQLiteInPlaceRollsBackOnIntegrityAndSchemaErrors(t *testing.T) {
	ctx := context.Background()
	rootDir := t.TempDir()
	dbPath := filepath.Join(rootDir, "data", "live.db")
	backupDir := filepath.Join(rootDir, "backups")

	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}

	settingsRepo := sqlite.NewSettingsRepo(db)
	if err := settingsRepo.Set(ctx, "site_title", "Live Untouched Title"); err != nil {
		t.Fatalf("seed site_title: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role) VALUES (1, 'liveuser', 'hash', 'admin')`); err != nil {
		t.Fatalf("seed live user: %v", err)
	}

	mgr, err := NewBackupManager(BackupManagerConfig{
		BackupDir:   backupDir,
		DBPath:      dbPath,
		BackupStore: db,
		Records:     newMemBackupRecordRepo(),
		Settings:    settingsRepo,
		Audit:       newMemAuditRepo(),
	})
	if err != nil {
		t.Fatalf("new backup manager: %v", err)
	}

	makeStagedCopy := func(t *testing.T, name string, mutate func(snap *sql.DB)) string {
		t.Helper()
		stagedPath := filepath.Join(t.TempDir(), name+".db")
		if err := db.VacuumInto(ctx, stagedPath); err != nil {
			t.Fatalf("vacuum snapshot for %s: %v", name, err)
		}
		snap, err := sql.Open("sqlite", stagedPath)
		if err != nil {
			t.Fatalf("open staged %s: %v", name, err)
		}
		mutate(snap)
		if err := snap.Close(); err != nil {
			t.Fatalf("close staged %s: %v", name, err)
		}
		return stagedPath
	}

	t.Run("missing-critical-table-users", func(t *testing.T) {
		staged := makeStagedCopy(t, "no-users", func(snap *sql.DB) {
			if _, err := snap.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`); err != nil {
				t.Fatalf("disable fk: %v", err)
			}
			if _, err := snap.ExecContext(ctx, `UPDATE settings SET value = 'Should Not Commit' WHERE key = 'site_title'`); err != nil {
				t.Fatalf("mutate staged setting: %v", err)
			}
			if _, err := snap.ExecContext(ctx, `DROP TABLE users`); err != nil {
				t.Fatalf("drop users table: %v", err)
			}
		})
		err := mgr.restoreSQLiteInPlace(ctx, db.SQL(), staged)
		if !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), "users") {
			t.Fatalf("expected ErrValidation mentioning missing users table, got %v", err)
		}
		if got, _ := settingsRepo.Get(ctx, "site_title"); got != "Live Untouched Title" {
			t.Fatalf("expected live DB untouched after rollback, got site_title=%q", got)
		}
	})

	t.Run("newer-core-schema-version", func(t *testing.T) {
		staged := makeStagedCopy(t, "newer-schema", func(snap *sql.DB) {
			if _, err := snap.ExecContext(ctx, `UPDATE settings SET value = 'Should Not Commit' WHERE key = 'site_title'`); err != nil {
				t.Fatalf("mutate staged setting: %v", err)
			}
			if _, err := snap.ExecContext(ctx, `INSERT INTO schema_migrations (module, version, name) VALUES ('core', 9999, 'future_migration.sql')`); err != nil {
				t.Fatalf("insert future migration: %v", err)
			}
		})
		err := mgr.restoreSQLiteInPlace(ctx, db.SQL(), staged)
		if !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), "9999") {
			t.Fatalf("expected ErrValidation for newer schema version, got %v", err)
		}
		if got, _ := settingsRepo.Get(ctx, "site_title"); got != "Live Untouched Title" {
			t.Fatalf("expected live DB untouched after rollback, got site_title=%q", got)
		}
	})

	t.Run("broken-foreign-key-rolls-back", func(t *testing.T) {
		// Ensure a table with an explicit FK to users(id) exists in both main and staged DB.
		if _, err := db.SQL().ExecContext(ctx, `CREATE TABLE IF NOT EXISTS fk_probe (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id))`); err != nil {
			t.Fatalf("create fk_probe: %v", err)
		}
		staged := makeStagedCopy(t, "broken-fk", func(snap *sql.DB) {
			if _, err := snap.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`); err != nil {
				t.Fatalf("disable fk: %v", err)
			}
			if _, err := snap.ExecContext(ctx, `UPDATE settings SET value = 'Corrupt Commit' WHERE key = 'site_title'`); err != nil {
				t.Fatalf("mutate staged setting: %v", err)
			}
			if _, err := snap.ExecContext(ctx, `INSERT INTO fk_probe (id, user_id) VALUES (1, 99999)`); err != nil {
				t.Fatalf("insert broken fk row: %v", err)
			}
		})
		err := mgr.restoreSQLiteInPlace(ctx, db.SQL(), staged)
		if !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), "foreign_key_check") {
			t.Fatalf("expected ErrValidation from foreign_key_check, got %v", err)
		}
		if got, _ := settingsRepo.Get(ctx, "site_title"); got != "Live Untouched Title" {
			t.Fatalf("expected live DB untouched after FK rollback, got site_title=%q", got)
		}
		var probeCnt int
		if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM fk_probe`).Scan(&probeCnt); err != nil {
			t.Fatalf("count fk_probe: %v", err)
		}
		if probeCnt != 0 {
			t.Fatalf("expected 0 fk_probe rows after rollback, got %d", probeCnt)
		}
	})
}

func TestRestoreBackupRejectsMismatchedManifestEngine(t *testing.T) {
	env := newTestBackupEnv(t)

	if err := env.postSvc.Create(env.ctx, &domain.Post{
		Title:  "Keep Live Post",
		BodyMD: "Must survive rejected cross-engine restore",
		Status: domain.PostStatusPublished,
	}); err != nil {
		t.Fatalf("create live post: %v", err)
	}

	rec := writeZipAndRecord(t, env, "cross-engine-pg", func(zw *zip.Writer) error {
		manifest := BackupManifest{
			ID:         "cross-engine-pg",
			Engine:     "postgres",
			CreatedAt:  time.Now().UTC(),
			DBFilename: "database-postgres.dump",
		}
		mb, err := json.Marshal(manifest)
		if err != nil {
			return err
		}
		mw, err := zw.Create(BackupManifestName)
		if err != nil {
			return err
		}
		if _, err := mw.Write(mb); err != nil {
			return err
		}
		dw, err := zw.Create("database-postgres.dump")
		if err != nil {
			return err
		}
		_, err = io.WriteString(dw, "-- fake pg dump\n")
		return err
	})

	err := env.mgr.RestoreBackup(env.ctx, rec.ID, "admin")
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for cross-engine manifest, got %v", err)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "logical json") {
		t.Fatalf("expected error to point to portable logical JSON migration workflow, got %v", err)
	}

	posts, err := sqlite.NewPostRepo(env.db).List(env.ctx, domain.PostFilter{})
	if err != nil {
		t.Fatalf("list live posts: %v", err)
	}
	if len(posts) != 1 || posts[0].Title != "Keep Live Post" {
		t.Fatalf("expected live data untouched after cross-engine rejection, got %+v", posts)
	}
}
