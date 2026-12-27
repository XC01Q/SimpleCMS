package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/module"
	coremod "github.com/simplecms/simplecms/internal/modules/core"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/web"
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
		"feature_datalogs":                    {"true"},
		"feature_constructs":                  {"true"},
		"feature_analytics":                   {"true"},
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

	// 3. Static assets: unversioned gets no-cache; versioned gets max-age=3600 + ETag and honors If-None-Match with 304 Not Modified.
	stUnver, err := http.Get(ts.URL + "/static/css/app.css")
	if err != nil {
		t.Fatalf("GET /static/css/app.css: %v", err)
	}
	_ = stUnver.Body.Close()
	if stUnver.StatusCode != http.StatusOK {
		t.Fatalf("GET unversioned static expected 200, got %d", stUnver.StatusCode)
	}
	if cc := stUnver.Header.Get("Cache-Control"); cc != "public, no-cache" {
		t.Fatalf("expected unversioned Cache-Control=public, no-cache, got %q", cc)
	}
	if stUnver.Header.Get("ETag") == "" {
		t.Fatal("expected ETag header on unversioned static asset")
	}

	stRes, err := http.Get(ts.URL + "/static/css/app.css?v=" + web.StaticVersion())
	if err != nil {
		t.Fatalf("GET /static/css/app.css?v=<version>: %v", err)
	}
	_ = stRes.Body.Close()
	if stRes.StatusCode != http.StatusOK {
		t.Fatalf("GET versioned static expected 200, got %d", stRes.StatusCode)
	}
	etag := stRes.Header.Get("ETag")
	if cc := stRes.Header.Get("Cache-Control"); cc != "public, max-age=3600" {
		t.Fatalf("expected versioned Cache-Control=public, max-age=3600, got %q", cc)
	}
	if etag == "" {
		t.Fatal("expected ETag header on versioned static asset")
	}
	req304, _ := http.NewRequest(http.MethodGet, ts.URL+"/static/css/app.css?v="+web.StaticVersion(), nil)
	req304.Header.Set("If-None-Match", etag)
	res304, err := http.DefaultClient.Do(req304)
	if err != nil {
		t.Fatalf("GET conditional static: %v", err)
	}
	_ = res304.Body.Close()
	if res304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", res304.StatusCode)
	}

	// 4. Rendered HTML versions app.css with ?v= and preserves unversioned background.js module script.
	homeRes, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	homeBody := readBodyStr(homeRes)
	if homeRes.StatusCode != http.StatusOK {
		t.Fatalf("GET / expected 200, got %d", homeRes.StatusCode)
	}
	if !strings.Contains(homeBody, "/static/css/app.css?v=") {
		t.Fatal("expected rendered HTML to contain /static/css/app.css?v=")
	}
	if !strings.Contains(homeBody, `<script type="module" src="/static/js/background.js"></script>`) {
		t.Fatal("expected rendered HTML to preserve unversioned <script type=\"module\" src=\"/static/js/background.js\"></script>")
	}

	// 5. Admin pages use semantic <h1 class="window-title mono">.
	for _, p := range []string{"/_sysadmin", "/_sysadmin/posts", "/_sysadmin/seo"} {
		res, gErr := admClient.Get(ts.URL + p)
		if gErr != nil {
			t.Fatalf("GET %s: %v", p, gErr)
		}
		body := readBodyStr(res)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", p, res.StatusCode)
		}
		if !strings.Contains(body, `<h1 class="window-title mono">`) {
			t.Fatalf("expected %s to contain <h1 class=\"window-title mono\">", p)
		}
	}
}

func TestCoreModuleHealthContextHonorsCanceledContext(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()

	coreModule := coremod.New(coremod.Deps{DB: db})
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	if err := coreModule.HealthContext(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from HealthContext, got %v", err)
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

	// 4. EventBus SubscribeTyped recovers from subscriber panic without blocking others.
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

	// 5. SQLite SchemaEpoch bumps on MigrateModule and VacuumInto writes atomically.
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
	umUserClient := createUserViaInviteE2E(t, ctx, nil, admClient, admCSRF, ts.URL, "usermgr", "UserMgrPass!2026", "reader")
	umUserCSRF := extractUserCSRF(t, umUserClient, ts.URL)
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
		"_csrf":       {umUserCSRF},
		"target_type": {evilTarget},
		"target_id":   {"1"},
		"body_md":     {"hello"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	cRes, err := umUserClient.Do(req)
	if err != nil {
		t.Fatalf("POST /comments invalid target_type: %v", err)
	}
	cBody := readBodyStr(cRes)
	if cRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /comments invalid target_type expected 400, got %d; body:\n%s", cRes.StatusCode, cBody)
	}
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

func TestPhase8_SecurityAuditFixes(t *testing.T) {
	db, srv, ts, _ := setupModerationServerE2E(t, "full")
	ctx := context.Background()
	admClient, admCSRF := loginAdminPanelE2E(t, ts.URL, "rootadm", "RootOperator!2026")
	settingsRepo := sqlite.NewSettingsRepo(db)

	// 1. Nonexistent static asset with valid If-None-Match ETag returns 404 (not 304).
	stReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/static/nonexistent-phase8.js", nil)
	stReq.Header.Set("If-None-Match", web.StaticETag())
	stRes, err := http.DefaultClient.Do(stReq)
	if err != nil {
		t.Fatalf("GET nonexistent static: %v", err)
	}
	_ = stRes.Body.Close()
	if stRes.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on nonexistent static asset with valid ETag, got %d", stRes.StatusCode)
	}

	// 2. GET / renders exactly one <h1 both without and with owner_banner_id set.
	_ = settingsRepo.Set(ctx, "owner_banner_id", "")
	homeNoBanner, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET / without banner: %v", err)
	}
	bodyNoBanner := readBodyStr(homeNoBanner)
	if homeNoBanner.StatusCode != http.StatusOK {
		t.Fatalf("GET / without banner expected 200, got %d", homeNoBanner.StatusCode)
	}
	if cnt := strings.Count(bodyNoBanner, "<h1"); cnt != 1 {
		t.Fatalf("expected exactly 1 <h1 on GET / without banner, got %d", cnt)
	}

	mediaRepo := sqlite.NewMediaRepo(db)
	if err := mediaRepo.Create(ctx, &domain.Media{
		ID:           "phase8-banner",
		OriginalName: "banner.png",
		StoredName:   "banner.png",
		MimeType:     "image/png",
		SizeBytes:    128,
		Width:        800,
		Height:       200,
	}); err != nil {
		t.Fatalf("create test banner media: %v", err)
	}
	if err := settingsRepo.Set(ctx, "owner_banner_id", "phase8-banner"); err != nil {
		t.Fatalf("set owner_banner_id: %v", err)
	}
	homeWithBanner, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET / with banner: %v", err)
	}
	bodyWithBanner := readBodyStr(homeWithBanner)
	if homeWithBanner.StatusCode != http.StatusOK {
		t.Fatalf("GET / with banner expected 200, got %d", homeWithBanner.StatusCode)
	}
	if cnt := strings.Count(bodyWithBanner, "<h1"); cnt != 1 {
		t.Fatalf("expected exactly 1 <h1 on GET / with banner, got %d", cnt)
	}

	// 3. Admin JSON exports set Cache-Control: no-store.
	for _, ep := range []string{"/_sysadmin/reactions/export.json", "/_sysadmin/comments/export.json"} {
		expRes, gErr := admClient.Get(ts.URL + ep)
		if gErr != nil {
			t.Fatalf("GET %s: %v", ep, gErr)
		}
		_ = expRes.Body.Close()
		if expRes.StatusCode != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", ep, expRes.StatusCode)
		}
		if cc := expRes.Header.Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("GET %s expected Cache-Control=no-store, got %q", ep, cc)
		}
	}

	// 4. POST /reports rejects backslash open-redirect payloads in return_to.
	userRepo := sqlite.NewUserRepo(db)
	root, err := userRepo.GetByUsername(ctx, "rootadm")
	if err != nil {
		t.Fatalf("load rootadm: %v", err)
	}
	post := &domain.Post{
		Slug:     "report-moderation-post",
		Title:    "Report Moderation Post",
		BodyMD:   "Body text",
		BodyHTML: "<p>Body text</p>",
		Status:   domain.PostStatusPublished,
		AuthorID: root.ID,
	}
	if err := srv.PostService().Create(ctx, post); err != nil {
		t.Fatalf("create post: %v", err)
	}

	reporterClient := createUserViaInviteE2E(t, ctx, nil, admClient, admCSRF, ts.URL, "reporter8", "ReporterPass!2026", "reader")
	reporterCSRF := extractUserCSRF(t, reporterClient, ts.URL)
	for _, badReturn := range []string{`/\evil.example`, `\\evil.example`} {
		repRes, rErr := reporterClient.PostForm(ts.URL+"/reports", url.Values{
			"_csrf":       {reporterCSRF},
			"target_type": {domain.ModTargetPost},
			"target_id":   {strings.TrimSpace(strconv.FormatInt(post.ID, 10))},
			"reason_code": {"spam"},
			"details":     {"test"},
			"return_to":   {badReturn},
		})
		if rErr != nil {
			t.Fatalf("POST /reports return_to=%q: %v", badReturn, rErr)
		}
		_ = repRes.Body.Close()
		if repRes.StatusCode != http.StatusSeeOther {
			t.Fatalf("POST /reports return_to=%q expected 303, got %d", badReturn, repRes.StatusCode)
		}
		loc := repRes.Header.Get("Location")
		if strings.Contains(loc, "evil.example") || strings.Contains(loc, "\\") || strings.HasPrefix(loc, "//") {
			t.Fatalf("unsafe redirect on return_to=%q: Location=%q", badReturn, loc)
		}
		if !strings.HasPrefix(loc, "/me") && !strings.HasPrefix(loc, "/?") && loc != "/" {
			t.Fatalf("expected redirect to /me or / for return_to=%q, got %q", badReturn, loc)
		}
	}

	// 5. GET /comments ignores untrusted ?msg= query parameters (no flash banner spoofing).
	cmtRes, err := http.Get(ts.URL + "/comments?target_type=post&target_id=" + strconv.FormatInt(post.ID, 10) + "&msg=SpoofedBanner")
	if err != nil {
		t.Fatalf("GET /comments spoofed msg: %v", err)
	}
	cmtBody := readBodyStr(cmtRes)
	if cmtRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /comments expected 200, got %d", cmtRes.StatusCode)
	}
	if strings.Contains(cmtBody, "SpoofedBanner") {
		t.Fatalf("GET /comments rendered untrusted ?msg= flash banner:\n%s", cmtBody)
	}
}

func TestPhase9_SecurityAndPaginationRegressions(t *testing.T) {
	db, srv, ts, _ := setupModerationServerE2E(t, "full")
	ctx := context.Background()
	admClient, admCSRF := loginAdminPanelE2E(t, ts.URL, "rootadm", "RootOperator!2026")
	userRepo := sqlite.NewUserRepo(db)
	root, err := userRepo.GetByUsername(ctx, "rootadm")
	if err != nil {
		t.Fatalf("load rootadm: %v", err)
	}

	post := &domain.Post{
		Slug:     "report-pagination-post",
		Title:    "Report Pagination Post",
		BodyMD:   "Body text",
		BodyHTML: "<p>Body text</p>",
		Status:   domain.PostStatusPublished,
		AuthorID: root.ID,
	}
	if err := srv.PostService().Create(ctx, post); err != nil {
		t.Fatalf("create post: %v", err)
	}

	// Seed 205 open reports + 5 dismissed reports directly via repo so ID > 200 and > 50 open pages exist.
	modRepo := sqlite.NewModerationRepo(db)
	var highReportID int64
	for i := 1; i <= 205; i++ {
		rep := &domain.ModerationReport{
			TargetType:  domain.ModTargetPost,
			TargetID:    post.ID,
			TargetLabel: fmt.Sprintf("rep-open-%03d", i),
			ReporterID:  root.ID,
			ReasonCode:  "spam",
			Details:     fmt.Sprintf("detail-%03d", i),
			Status:      domain.ReportStatusOpen,
		}
		if err := modRepo.CreateReport(ctx, rep); err != nil {
			t.Fatalf("create open report %d: %v", i, err)
		}
		if i == 205 {
			highReportID = rep.ID
		}
	}
	for i := 1; i <= 5; i++ {
		rep := &domain.ModerationReport{
			TargetType:  domain.ModTargetPost,
			TargetID:    post.ID,
			TargetLabel: fmt.Sprintf("rep-dismissed-%02d", i),
			ReporterID:  root.ID,
			ReasonCode:  "spam",
			Details:     fmt.Sprintf("dismissed-%02d", i),
			Status:      domain.ReportStatusDismissed,
		}
		if err := modRepo.CreateReport(ctx, rep); err != nil {
			t.Fatalf("create dismissed report %d: %v", i, err)
		}
	}
	if highReportID <= 200 {
		t.Fatalf("expected seeded report ID > 200, got %d", highReportID)
	}

	// 1. ?tab=reports&page=2 shows page 2 items, ← link, aria-label="Pagination", aria-current="page".
	p2Res, err := admClient.Get(ts.URL + "/_sysadmin/moderation?tab=reports&page=2")
	if err != nil {
		t.Fatalf("GET reports page 2: %v", err)
	}
	p2Body := readBodyStr(p2Res)
	if p2Res.StatusCode != http.StatusOK {
		t.Fatalf("reports page 2 expected 200, got %d", p2Res.StatusCode)
	}
	for _, want := range []string{
		`REPORTS (205)`,
		`aria-label="Pagination"`,
		`aria-current="page">2</span>`,
		`aria-label="Previous page"`,
		`>←</a>`,
		`page=1`,
		`aria-label="Next page"`,
		`page=3`,
		`rep-open-155`,
		`rep-open-106`,
	} {
		if !strings.Contains(p2Body, want) {
			t.Fatalf("reports page 2 missing %q", want)
		}
	}
	if strings.Contains(p2Body, "rep-open-205") || strings.Contains(p2Body, "rep-open-105") {
		t.Fatal("reports page 2 contained items belonging to page 1 or page 3")
	}

	// 2. Empty high page (?tab=reports&page=99) renders empty state AND ← previous-page link.
	p99Res, err := admClient.Get(ts.URL + "/_sysadmin/moderation?tab=reports&page=99")
	if err != nil {
		t.Fatalf("GET reports page 99: %v", err)
	}
	p99Body := readBodyStr(p99Res)
	if p99Res.StatusCode != http.StatusOK {
		t.Fatalf("reports page 99 expected 200, got %d", p99Res.StatusCode)
	}
	if !strings.Contains(p99Body, "No content reports in queue.") {
		t.Fatal("reports page 99 missing empty state message")
	}
	if !strings.Contains(p99Body, "REPORTS (205)") {
		t.Fatal("reports page 99 did not keep total REPORTS (205) badge")
	}
	if !strings.Contains(p99Body, `>←</a>`) || !strings.Contains(p99Body, `page=98`) {
		t.Fatal("reports page 99 missing previous-page ← link to page=98")
	}
	if strings.Contains(p99Body, `aria-label="Next page"`) {
		t.Fatal("reports page 99 unexpectedly rendered next-page link")
	}

	// 3. page=100000 (max) and page=999999999999999999 (above max) clamped cleanly without overflow.
	for _, rawPage := range []string{"100000", "999999999999999999"} {
		res, gErr := admClient.Get(ts.URL + "/_sysadmin/moderation?tab=reports&page=" + rawPage)
		if gErr != nil {
			t.Fatalf("GET reports page=%s: %v", rawPage, gErr)
		}
		body := readBodyStr(res)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("reports page=%s expected 200, got %d", rawPage, res.StatusCode)
		}
		if !strings.Contains(body, `aria-current="page">100000</span>`) {
			t.Fatalf("reports page=%s did not clamp to 100000", rawPage)
		}
		if !strings.Contains(body, "No content reports in queue.") || !strings.Contains(body, `page=99999`) {
			t.Fatalf("reports page=%s missing empty state or prev link to 99999", rawPage)
		}
	}

	// 4. Negative (-5), zero (0), and malformed (abc) pages safely render page 1.
	for _, rawPage := range []string{"-5", "0", "abc"} {
		res, gErr := admClient.Get(ts.URL + "/_sysadmin/moderation?tab=reports&page=" + rawPage)
		if gErr != nil {
			t.Fatalf("GET reports page=%s: %v", rawPage, gErr)
		}
		body := readBodyStr(res)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("reports page=%s expected 200, got %d", rawPage, res.StatusCode)
		}
		if !strings.Contains(body, `aria-current="page">1</span>`) || !strings.Contains(body, "rep-open-205") {
			t.Fatalf("reports page=%s did not safely fall back to page 1", rawPage)
		}
		if strings.Contains(body, `aria-label="Previous page"`) {
			t.Fatalf("reports page=%s unexpectedly rendered previous-page link on page 1", rawPage)
		}
	}

	// 5. Pagination combined with report_status=open preserves report_status=open in prev/next URLs.
	fltRes, err := admClient.Get(ts.URL + "/_sysadmin/moderation?tab=reports&page=2&report_status=open")
	if err != nil {
		t.Fatalf("GET filtered reports page 2: %v", err)
	}
	fltBody := readBodyStr(fltRes)
	if fltRes.StatusCode != http.StatusOK {
		t.Fatalf("filtered reports page 2 expected 200, got %d", fltRes.StatusCode)
	}
	if !strings.Contains(fltBody, `page=1&amp;report_status=open`) || !strings.Contains(fltBody, `page=3&amp;report_status=open`) {
		t.Fatal("filtered reports pagination did not preserve report_status=open in prev/next links")
	}

	// 6. Report ID > 200 retrieved & actioned via HandleReportAction (proves old 200-item cap is gone).
	actRes, err := admClient.PostForm(ts.URL+fmt.Sprintf("/_sysadmin/moderation/reports/%d/action", highReportID), url.Values{
		"_csrf":       {admCSRF},
		"action_type": {domain.ModActionHide},
		"reason":      {"phase9 high id test"},
	})
	if err != nil {
		t.Fatalf("POST action for report %d: %v", highReportID, err)
	}
	_ = actRes.Body.Close()
	if actRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST action for report %d expected 303, got %d", highReportID, actRes.StatusCode)
	}
	if loc := actRes.Header.Get("Location"); !strings.Contains(loc, "saved=action") {
		t.Fatalf("POST action for report %d expected saved=action redirect, got %q", highReportID, loc)
	}
	updatedRep, err := modRepo.GetReportByID(ctx, highReportID)
	if err != nil {
		t.Fatalf("reload report %d: %v", highReportID, err)
	}
	if updatedRep.Status != domain.ReportStatusResolved {
		t.Fatalf("expected report %d status=%s after action, got %s", highReportID, domain.ReportStatusResolved, updatedRep.Status)
	}

	// 7. POST /reports rejects encoded backslash, CRLF, and tab in return_to.
	reporterClient := createUserViaInviteE2E(t, ctx, nil, admClient, admCSRF, ts.URL, "reporter9", "ReporterPass!2026", "reader")
	reporterCSRF := extractUserCSRF(t, reporterClient, ts.URL)
	for _, badReturn := range []string{`/%5cevil.example`, `/ok%0d%0aSet-Cookie:a=b`, "/ok\tevil", `/ok%09evil`} {
		repRes, rErr := reporterClient.PostForm(ts.URL+"/reports", url.Values{
			"_csrf":       {reporterCSRF},
			"target_type": {domain.ModTargetPost},
			"target_id":   {strconv.FormatInt(post.ID, 10)},
			"reason_code": {"spam"},
			"details":     {"phase9 redirect check"},
			"return_to":   {badReturn},
		})
		if rErr != nil {
			t.Fatalf("POST /reports return_to=%q: %v", badReturn, rErr)
		}
		_ = repRes.Body.Close()
		if repRes.StatusCode != http.StatusSeeOther {
			t.Fatalf("POST /reports return_to=%q expected 303, got %d", badReturn, repRes.StatusCode)
		}
		loc := repRes.Header.Get("Location")
		if strings.Contains(loc, "evil") || strings.Contains(loc, "Set-Cookie") || strings.ContainsAny(loc, "\r\n\t\\") || strings.HasPrefix(loc, "//") {
			t.Fatalf("unsafe redirect for return_to=%q: Location=%q", badReturn, loc)
		}
		if !strings.HasPrefix(loc, "/me") {
			t.Fatalf("expected safe /me redirect for return_to=%q, got %q", badReturn, loc)
		}
	}

	// 8. Static cache headers: exact ?v=<StaticVersion()> gets max-age=3600; spoofed ?v=spoof gets no-cache;
	// If-None-Match "*" and `"other", <etag>` return 304 for existing files and 404 for nonexistent files.
	verRes, err := http.Get(ts.URL + "/static/css/app.css?v=" + web.StaticVersion())
	if err != nil {
		t.Fatalf("GET versioned static: %v", err)
	}
	_ = verRes.Body.Close()
	if verRes.StatusCode != http.StatusOK {
		t.Fatalf("versioned static expected 200, got %d", verRes.StatusCode)
	}
	if cc := verRes.Header.Get("Cache-Control"); cc != "public, max-age=3600" {
		t.Fatalf("versioned static expected Cache-Control=public, max-age=3600, got %q", cc)
	}
	etag := verRes.Header.Get("ETag")
	if etag == "" {
		t.Fatal("versioned static missing ETag")
	}

	spoofRes, err := http.Get(ts.URL + "/static/css/app.css?v=spoof")
	if err != nil {
		t.Fatalf("GET spoofed static: %v", err)
	}
	_ = spoofRes.Body.Close()
	if spoofRes.StatusCode != http.StatusOK {
		t.Fatalf("spoofed static expected 200, got %d", spoofRes.StatusCode)
	}
	if cc := spoofRes.Header.Get("Cache-Control"); cc != "public, no-cache" {
		t.Fatalf("spoofed static expected Cache-Control=public, no-cache, got %q", cc)
	}

	for _, inm := range []string{"*", `"other", ` + etag} {
		reqOK, _ := http.NewRequest(http.MethodGet, ts.URL+"/static/css/app.css?v="+web.StaticVersion(), nil)
		reqOK.Header.Set("If-None-Match", inm)
		resOK, dErr := http.DefaultClient.Do(reqOK)
		if dErr != nil {
			t.Fatalf("GET existing static If-None-Match=%q: %v", inm, dErr)
		}
		_ = resOK.Body.Close()
		if resOK.StatusCode != http.StatusNotModified {
			t.Fatalf("existing static If-None-Match=%q expected 304, got %d", inm, resOK.StatusCode)
		}

		reqMiss, _ := http.NewRequest(http.MethodGet, ts.URL+"/static/does-not-exist-phase9.css", nil)
		reqMiss.Header.Set("If-None-Match", inm)
		resMiss, mErr := http.DefaultClient.Do(reqMiss)
		if mErr != nil {
			t.Fatalf("GET nonexistent static If-None-Match=%q: %v", inm, mErr)
		}
		_ = resMiss.Body.Close()
		if resMiss.StatusCode != http.StatusNotFound {
			t.Fatalf("nonexistent static If-None-Match=%q expected 404, got %d", inm, resMiss.StatusCode)
		}
	}

	// 9. Admin ?ok= allowlist & ?err= sanitization.
	spoofOKRes, err := admClient.Get(ts.URL + "/_sysadmin/comments?ok=SpoofedBanner")
	if err != nil {
		t.Fatalf("GET /_sysadmin/comments?ok=SpoofedBanner: %v", err)
	}
	spoofOKBody := readBodyStr(spoofOKRes)
	if spoofOKRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /_sysadmin/comments?ok=SpoofedBanner expected 200, got %d", spoofOKRes.StatusCode)
	}
	if strings.Contains(spoofOKBody, "SpoofedBanner") {
		t.Fatal("/_sysadmin/comments rendered untrusted ?ok=SpoofedBanner")
	}
	if strings.Contains(spoofOKBody, "alert success mono") {
		t.Fatal("/_sysadmin/comments rendered empty success banner for untrusted ?ok=")
	}

	validOKRes, err := admClient.Get(ts.URL + "/_sysadmin/comments?ok=settings_saved")
	if err != nil {
		t.Fatalf("GET /_sysadmin/comments?ok=settings_saved: %v", err)
	}
	validOKBody := readBodyStr(validOKRes)
	if validOKRes.StatusCode != http.StatusOK || !strings.Contains(validOKBody, "Runtime settings saved.") {
		t.Fatalf("expected allowlisted ?ok=settings_saved to render translated banner (status=%d)", validOKRes.StatusCode)
	}

	longErr := "err-\x00\x07\x1f" + strings.Repeat("a", 250) + "\x7f"
	expectedErr := "err-" + strings.Repeat("a", 196)
	for _, ep := range []string{"/_sysadmin/comments?err=", "/_sysadmin/moderation?err="} {
		errRes, gErr := admClient.Get(ts.URL + ep + url.QueryEscape(longErr))
		if gErr != nil {
			t.Fatalf("GET %s: %v", ep, gErr)
		}
		errBody := readBodyStr(errRes)
		if errRes.StatusCode != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", ep, errRes.StatusCode)
		}
		if !strings.Contains(errBody, expectedErr) {
			t.Fatalf("GET %s did not contain sanitized error prefix/cap", ep)
		}
		if strings.Contains(errBody, "err-"+strings.Repeat("a", 197)) {
			t.Fatalf("GET %s did not cap ?err= at 200 runes", ep)
		}
		if strings.ContainsAny(errBody, "\x00\x07\x1f\x7f") {
			t.Fatalf("GET %s retained ASCII control characters from ?err=", ep)
		}
	}
}
