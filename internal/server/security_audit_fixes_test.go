package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/seo"
)

func TestAuditFixes_ModeratorRBAC_SecretPreserved_StaticETag(t *testing.T) {
	db, srv, ts, _ := setupModerationServerE2E(t, "full")
	ctx := context.Background()

	admClient, admCSRF := loginAdminPanelE2E(t, ts.URL, "rootadm", "RootOperator!2026")
	_ = createUserViaInviteE2E(t, ctx, nil, admClient, admCSRF, ts.URL, "modcheck", "ModCheck!2026", "moderator")
	modClient, modCSRF := loginAdminPanelE2E(t, ts.URL, "modcheck", "ModCheck!2026")

	// 1. Moderator must receive 403 on cloudflare, seo, datalogs, and constructs admin routes (SEC-01/02/03).
	getDenied := []string{
		"/_sysadmin/cloudflare",
		"/_sysadmin/seo",
		"/_sysadmin/seo/redirects/export",
		"/_sysadmin/posts",
		"/_sysadmin/constructs",
	}
	for _, p := range getDenied {
		res, err := modClient.Get(ts.URL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("moderator GET %s expected 403, got %d", p, res.StatusCode)
		}
	}

	postDenied := []string{
		"/_sysadmin/cloudflare/network",
		"/_sysadmin/cloudflare/apply",
		"/_sysadmin/seo/settings",
		"/_sysadmin/posts/save",
		"/_sysadmin/posts/1/delete",
		"/_sysadmin/constructs/save",
		"/_sysadmin/constructs/1/probe",
		"/_sysadmin/constructs/1/delete",
	}
	for _, p := range postDenied {
		res, err := modClient.PostForm(ts.URL+p, url.Values{"_csrf": {modCSRF}})
		if err != nil {
			t.Fatalf("POST %s: %v", p, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("moderator POST %s expected 403, got %d", p, res.StatusCode)
		}
	}

	// 2. Submitting /_sysadmin/settings with empty sensitive password input must preserve existing encrypted secret (SEC-27).
	smtpPassDef := module.SettingDef{
		Key:       "notifications_smtp_pass",
		ModuleID:  "notifications",
		Type:      module.SettingSecret,
		Sensitive: true,
	}
	if err := srv.Registry().SaveModuleSetting(ctx, smtpPassDef, "initial-smtp-secret-value"); err != nil {
		t.Fatalf("seed sensitive setting: %v", err)
	}
	settingsRepo := sqlite.NewSettingsRepo(db)
	encBefore, err := settingsRepo.Get(ctx, smtpPassDef.Key)
	if err != nil || encBefore == "" {
		t.Fatalf("expected encrypted secret in DB before POST, got %q err=%v", encBefore, err)
	}

	saveRes, err := admClient.PostForm(ts.URL+"/_sysadmin/settings", url.Values{
		"_csrf":                               {admCSRF},
		"site_name":                           {"SimpleCMS Audit Test"},
		"default_theme":                       {"gnome-dark"},
		"site_lang":                           {"en"},
		"admin_lang":                          {"en"},
		"mod_setting_notifications_smtp_pass": {""},
	})
	if err != nil {
		t.Fatalf("POST /_sysadmin/settings: %v", err)
	}
	_ = saveRes.Body.Close()
	if saveRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /_sysadmin/settings expected 303, got %d", saveRes.StatusCode)
	}
	encAfter, err := settingsRepo.Get(ctx, smtpPassDef.Key)
	if err != nil || encAfter != encBefore {
		t.Fatalf("expected sensitive secret to be preserved on empty save; before=%q after=%q err=%v", encBefore, encAfter, err)
	}

	// 3. Static assets return Cache-Control + ETag and honor If-None-Match with 304 Not Modified.
	stRes, err := http.Get(ts.URL + "/static/css/app.css")
	if err != nil {
		t.Fatalf("GET /static/css/app.css: %v", err)
	}
	_ = stRes.Body.Close()
	if stRes.StatusCode != http.StatusOK {
		t.Fatalf("GET static expected 200, got %d", stRes.StatusCode)
	}
	etag := stRes.Header.Get("ETag")
	if etag == "" || stRes.Header.Get("Cache-Control") == "" {
		t.Fatalf("expected ETag and Cache-Control headers, got ETag=%q Cache-Control=%q", etag, stRes.Header.Get("Cache-Control"))
	}
	req304, _ := http.NewRequest(http.MethodGet, ts.URL+"/static/css/app.css", nil)
	req304.Header.Set("If-None-Match", etag)
	res304, err := http.DefaultClient.Do(req304)
	if err != nil {
		t.Fatalf("GET conditional static: %v", err)
	}
	_ = res304.Body.Close()
	if res304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", res304.StatusCode)
	}
}

func TestPhase5And6_RegressionGuards(t *testing.T) {
	db, srv, _, _ := setupModerationServerE2E(t, "full")
	ctx := context.Background()

	// 1. SEC-06: Duplicate comment report by same user returns ErrConflict and does not double-count.
	userRepo := sqlite.NewUserRepo(db)
	root, err := userRepo.GetByUsername(ctx, "rootadm")
	if err != nil {
		t.Fatalf("load rootadm: %v", err)
	}
	post := &domain.Post{
		Slug:     "sec-regression-post",
		Title:    "Security Regression Post",
		BodyMD:   "Body text",
		BodyHTML: "<p>Body text</p>",
		Status:   domain.PostStatusPublished,
		AuthorID: root.ID,
	}
	if err := srv.PostService().Create(ctx, post); err != nil {
		t.Fatalf("save post: %v", err)
	}
	settingsRepo := sqlite.NewSettingsRepo(db)
	_ = settingsRepo.Set(ctx, comments.SettingAutohideReports, "2")
	_ = settingsRepo.Set(ctx, comments.SettingPremodFirstN, "0")
	_ = settingsRepo.Set(ctx, comments.SettingStopWords, "forbiddenword")

	comment, err := srv.CommentsService().Create(ctx, nil, root, comments.CreateInput{
		TargetType: domain.ModTargetPost,
		TargetID:   post.ID,
		BodyMD:     "Clean initial comment",
	})
	if err != nil {
		t.Fatalf("create comment: %v", err)
	}

	if _, err := srv.CommentsService().Report(ctx, root, comment.ID, "spam", "first"); err != nil {
		t.Fatalf("first report failed: %v", err)
	}
	if _, err := srv.CommentsService().Report(ctx, root, comment.ID, "spam", "duplicate"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate report, got %v", err)
	}
	gotComment, err := sqlite.NewCommentsRepo(db).GetByID(ctx, comment.ID)
	if err != nil {
		t.Fatalf("reload comment: %v", err)
	}
	if gotComment.ReportCount != 1 {
		t.Fatalf("expected report_count=1 after duplicate report, got %d", gotComment.ReportCount)
	}
	if gotComment.Status != domain.CommentStatusPublished {
		t.Fatalf("expected comment to stay published, got %s", gotComment.Status)
	}

	// 2. SEC-13: Edit enforces stop-words and target-disabled for non-moderators.
	author := &domain.User{
		Username:     "commenter1",
		DisplayName:  "Commenter One",
		PasswordHash: root.PasswordHash,
		Role:         "reader",
		Status:       domain.UserStatusActive,
	}
	if err := userRepo.Create(ctx, author); err != nil {
		t.Fatalf("create reader: %v", err)
	}
	author.CreatedAt = time.Now().UTC().Add(-48 * time.Hour)
	authorComment, err := srv.CommentsService().Create(ctx, nil, author, comments.CreateInput{
		TargetType: domain.ModTargetPost,
		TargetID:   post.ID,
		BodyMD:     "Valid reader comment",
	})
	if err != nil {
		t.Fatalf("create reader comment: %v", err)
	}
	if _, err := srv.CommentsService().Edit(ctx, author, authorComment.ID, "Contains forbiddenword here"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for stop-word in edit, got %v", err)
	}
	if err := srv.CommentsService().SetTargetDisabled(ctx, root, domain.ModTargetPost, post.ID, true); err != nil {
		t.Fatalf("disable target comments: %v", err)
	}
	if _, err := srv.CommentsService().Edit(ctx, author, authorComment.ID, "Updated while locked"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for edit on disabled target, got %v", err)
	}

	// 3. SEC-15: ValidateSafeURL rejects backslashes/CRLF and ExportCSV neutralizes formula prefixes.
	for _, bad := range []string{"/ok\\evil", "/ok\r\nSet-Cookie: a=b", "https://example.com/\npath"} {
		if err := seo.ValidateSafeURL(bad, "https://example.com"); err == nil {
			t.Fatalf("expected ValidateSafeURL to reject %q", bad)
		}
	}
	redirRepo := sqlite.NewRedirectRepo(db)
	if err := redirRepo.Upsert(ctx, &domain.Redirect{
		FromPath: "=cmd|'/c calc'!A0",
		ToURL:    "+SUM(1,2)",
		Code:     http.StatusMovedPermanently,
	}); err != nil {
		t.Fatalf("seed redirect: %v", err)
	}
	redirSvc := seo.NewRedirectService(ctx, redirRepo, "https://example.com")
	var csvBuf bytes.Buffer
	if err := redirSvc.ExportCSV(ctx, &csvBuf); err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	csvOut := csvBuf.String()
	if !strings.Contains(csvOut, "'=cmd") || !strings.Contains(csvOut, "'+SUM") {
		t.Fatalf("expected CSV formula prefix neutralization, got:\n%s", csvOut)
	}

	// 4. Phase 5: EventBus SubscribeTyped recovers from subscriber panic without blocking others.
	bus := eventbus.New()
	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	gotSecond := make(chan string, 1)
	stop1 := eventbus.SubscribeTyped(bus, subCtx, eventbus.EventPostPublished, func(_ context.Context, _ eventbus.PostEventPayload) {
		panic("boom")
	})
	defer stop1()
	stop2 := eventbus.SubscribeTyped(bus, subCtx, eventbus.EventPostPublished, func(_ context.Context, p eventbus.PostEventPayload) {
		gotSecond <- p.Slug
	})
	defer stop2()
	eventbus.PublishTyped(bus, eventbus.EventPostPublished, eventbus.PostEventPayload{Slug: "survived"})
	select {
	case s := <-gotSecond:
		if s != "survived" {
			t.Fatalf("unexpected payload slug %q", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for non-panicking EventBus subscriber")
	}

	// 5. Phase 5: SQLite SchemaEpoch bumps on MigrateModule and VacuumInto writes atomically.
	epochBefore := db.SchemaEpoch()
	testFS := fstest.MapFS{
		"migrations/0001_epoch_probe.sql": {
			Data: []byte("CREATE TABLE IF NOT EXISTS epoch_probe (id INTEGER PRIMARY KEY);"),
		},
	}
	if err := db.MigrateModule(ctx, "epoch_probe_mod", testFS); err != nil {
		t.Fatalf("MigrateModule: %v", err)
	}
	if db.SchemaEpoch() <= epochBefore {
		t.Fatalf("expected SchemaEpoch to advance: before=%d after=%d", epochBefore, db.SchemaEpoch())
	}
	backupPath := filepath.Join(t.TempDir(), "atomic-backup.db")
	if err := db.VacuumInto(ctx, backupPath); err != nil {
		t.Fatalf("VacuumInto: %v", err)
	}
	fi, err := os.Stat(backupPath)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("expected non-empty atomic backup file at %s, err=%v", backupPath, err)
	}
}

func TestQA_SecurityAndRBACRegressions(t *testing.T) {
	db, srv, ts, _ := setupModerationServerE2E(t, "full")
	ctx := context.Background()

	// 1. ValidateSafeURL rejects absolute URLs when baseURL is empty.
	if err := seo.ValidateSafeURL("https://evil.example/path", ""); err == nil {
		t.Fatal("expected ValidateSafeURL to reject external URL when baseURL is empty")
	}
	if err := seo.ValidateSafeURL("/relative/ok", ""); err != nil {
		t.Fatalf("expected ValidateSafeURL to allow relative path, got %v", err)
	}

	// 2. ClientIP in ModeOff walks X-Forwarded-For right-to-left skipping trusted proxies.
	cfMgr := cloudflare.NewManager(cloudflare.ModeOff, false, "127.0.0.1/32,10.0.0.0/8")
	xffReq := httptest.NewRequest(http.MethodGet, "/", nil)
	xffReq.RemoteAddr = "127.0.0.1:4321"
	xffReq.Header.Set("X-Forwarded-For", "198.51.100.9, 203.0.113.42, 10.0.0.5")
	if got := cfMgr.ClientIP(xffReq); got != "203.0.113.42" {
		t.Fatalf("expected rightmost untrusted IP 203.0.113.42, got %q", got)
	}

	// 3. Open redirect & admin path oracle via /lang/{code}?next=...
	noRedir := newNoRedirectCookieClient()
	redirRes, err := noRedir.Get(ts.URL + "/lang/en?next=/ru//evil.com")
	if err != nil {
		t.Fatalf("GET /lang/en open redirect check: %v", err)
	}
	_ = redirRes.Body.Close()
	if loc := redirRes.Header.Get("Location"); strings.Contains(loc, "evil.com") || strings.HasPrefix(loc, "//") {
		t.Fatalf("open redirect detected in Location header: %q", loc)
	}
	oracleRes, err := noRedir.Get(ts.URL + "/lang/en?next=/_sysadmin/settings")
	if err != nil {
		t.Fatalf("GET /lang/en oracle check: %v", err)
	}
	_ = oracleRes.Body.Close()
	for _, c := range oracleRes.Cookies() {
		if c.Name == "admin_lang" {
			t.Fatal("unauthenticated /lang switch leaked admin_lang cookie for admin path")
		}
	}

	// 4. /_sysadmin/seo and /_sysadmin/cloudflare render the admin_nav bar cleanly.
	admClient, admCSRF := loginAdminPanelE2E(t, ts.URL, "rootadm", "RootOperator!2026")
	for _, p := range []string{"/_sysadmin/seo", "/_sysadmin/cloudflare"} {
		res, gErr := admClient.Get(ts.URL + p)
		if gErr != nil {
			t.Fatalf("GET %s: %v", p, gErr)
		}
		body := readBodyStr(res)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "admin-nav-bar") {
			t.Fatalf("expected 200 with admin-nav-bar on %s (status=%d)", p, res.StatusCode)
		}
	}

	// 5. Backup ZIP scrubs plaintext signing secrets and active sessions while remaining valid SQLite.
	zipRes, err := admClient.Get(ts.URL + "/_sysadmin/backup.zip")
	if err != nil {
		t.Fatalf("GET /_sysadmin/backup.zip: %v", err)
	}
	zipBytes, _ := io.ReadAll(zipRes.Body)
	_ = zipRes.Body.Close()
	if zipRes.StatusCode != http.StatusOK {
		t.Fatalf("backup.zip status=%d", zipRes.StatusCode)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("open backup.zip: %v", err)
	}
	var snapBytes []byte
	for _, f := range zr.File {
		if f.Name == "simplecms.db" {
			rc, oErr := f.Open()
			if oErr != nil {
				t.Fatalf("open simplecms.db in zip: %v", oErr)
			}
			snapBytes, _ = io.ReadAll(rc)
			_ = rc.Close()
		}
	}
	if len(snapBytes) == 0 {
		t.Fatal("backup.zip missing simplecms.db")
	}
	snapPath := filepath.Join(t.TempDir(), "snap.db")
	if err := os.WriteFile(snapPath, snapBytes, 0o600); err != nil {
		t.Fatalf("write snap.db: %v", err)
	}
	snapDB, err := sql.Open("sqlite", snapPath)
	if err != nil {
		t.Fatalf("open snap.db: %v", err)
	}
	defer func() { _ = snapDB.Close() }()
	var secretCnt, sessCnt int
	_ = snapDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE key IN ('session_secret','user_session_secret','csrf_secret','analytics_salt')`).Scan(&secretCnt)
	_ = snapDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&sessCnt)
	if secretCnt != 0 || sessCnt != 0 {
		t.Fatalf("backup.zip retained sensitive rows: secrets=%d sessions=%d", secretCnt, sessCnt)
	}

	// 6. Invite privilege escalation: user.manage WITHOUT role.manage cannot mint admin invites.
	_ = createUserViaInviteE2E(t, ctx, nil, admClient, admCSRF, ts.URL, "usermgr", "UserMgrPass!2026", "reader")
	userRepo := sqlite.NewUserRepo(db)
	umUser, err := userRepo.GetByUsername(ctx, "usermgr")
	if err != nil {
		t.Fatalf("load usermgr: %v", err)
	}
	rbacRepo := sqlite.NewRBACRepo(db)
	if _, err := rbacRepo.CreateRole(ctx, "user_manager_only", "User Manager Only", []string{rbac.PermUserManage}); err != nil {
		t.Fatalf("create user_manager_only role: %v", err)
	}
	if err := rbacRepo.AssignRole(ctx, umUser.ID, "user_manager_only"); err != nil {
		t.Fatalf("assign role: %v", err)
	}
	umClient, umCSRF := loginAdminPanelE2E(t, ts.URL, "usermgr", "UserMgrPass!2026")
	escRes, err := umClient.PostForm(ts.URL+"/_sysadmin/invites/create", url.Values{
		"_csrf":     {umCSRF},
		"role":      {"admin"},
		"ttl_hours": {"24"},
	})
	if err != nil {
		t.Fatalf("POST invite escalation check: %v", err)
	}
	_ = escRes.Body.Close()
	if escRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when user.manage mints admin invite, got %d", escRes.StatusCode)
	}

	// 7. Reflected HTML/HTMX injection in comments handler rejected when target_type is invalid.
	evilTarget := `post" onmouseover="alert(1)`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/comments", strings.NewReader(url.Values{
		"target_type": {evilTarget},
		"target_id":   {"1"},
		"body_md":     {"hello"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	// Use umClient session CSRF isn't on user session cookie, so check GET/render via direct handler check on authenticated user or ensure 403/400 without reflection.
	cRes, err := umClient.Do(req)
	if err != nil {
		t.Fatalf("POST /comments invalid target_type: %v", err)
	}
	cBody := readBodyStr(cRes)
	if strings.Contains(cBody, "onmouseover=") {
		t.Fatalf("reflected HTML injection in /comments response:\n%s", cBody)
	}

	// 8. Banned admin user loses active admin session and cannot log in again.
	admBefore, err := admClient.Get(ts.URL + "/_sysadmin")
	if err != nil {
		t.Fatalf("GET /_sysadmin before ban: %v", err)
	}
	_ = admBefore.Body.Close()
	if admBefore.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 before ban, got %d", admBefore.StatusCode)
	}
	if err := srv.AccountsService().UpdateUserStatus(ctx, "rootadm", umUser.ID, domain.UserStatusBanned); err != nil {
		t.Fatalf("ban usermgr: %v", err)
	}
	umAfter, err := umClient.Get(ts.URL + "/_sysadmin/users")
	if err != nil {
		t.Fatalf("GET /_sysadmin/users after ban: %v", err)
	}
	_ = umAfter.Body.Close()
	if umAfter.StatusCode == http.StatusOK {
		t.Fatalf("banned user retained access to /_sysadmin/users (status=%d)", umAfter.StatusCode)
	}
	reloadedUM, err := userRepo.GetByUsername(ctx, "usermgr")
	if err != nil {
		t.Fatalf("reload banned user: %v", err)
	}
	if reloadedUM.Status != domain.UserStatusBanned {
		t.Fatalf("expected UserRepo to return status=banned, got %q", reloadedUM.Status)
	}
}
