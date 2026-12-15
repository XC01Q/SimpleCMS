package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
)

func setupModerationServerE2E(t *testing.T, preset string) (*sqlite.DB, *server.Server, *httptest.Server, *eventbus.Bus) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	srv := server.New(config.Config{
		Addr:          ":0",
		MediaDir:      t.TempDir(),
		BaseURL:       "https://community.example.com",
		Secret:        "moderation-e2e-master-secret-01234567",
		AdminPath:     "/_sysadmin",
		Preset:        preset,
		AutoSetup:     true,
		AutoAdminUser: "rootadm",
		AutoAdminPass: "RootOperator!2026",
		AutoSiteName:  "ModNode",
	}, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := srv.SetupService().RunHeadlessAutoSetup(ctx, config.Config{
		AutoSetup:     true,
		AutoAdminUser: "rootadm",
		AutoAdminPass: "RootOperator!2026",
		AutoSiteName:  "ModNode",
		BaseURL:       "https://community.example.com",
	}); err != nil {
		t.Fatalf("auto setup: %v", err)
	}

	bgCtx, bgCancel := context.WithCancel(ctx)
	if err := srv.StartBackgroundWorkers(bgCtx); err != nil {
		bgCancel()
		t.Fatalf("start background workers: %v", err)
	}
	t.Cleanup(func() {
		bgCancel()
		srv.Registry().StopJobs()
	})

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return db, srv, ts, bus
}

func loginAdminPanelE2E(t *testing.T, tsURL, username, password string) (*http.Client, string) {
	t.Helper()
	client := newNoRedirectCookieClient()
	lgGet, err := client.Get(tsURL + "/_sysadmin/login")
	if err != nil {
		t.Fatalf("GET admin login: %v", err)
	}
	csrf := extractCSRF(t, readBodyStr(lgGet))
	res, err := client.PostForm(tsURL+"/_sysadmin/login", url.Values{
		"_csrf":    {csrf},
		"username": {username},
		"password": {password},
	})
	if err != nil {
		t.Fatalf("POST admin login: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin login for %s expected 303, got %d", username, res.StatusCode)
	}
	return client, extractCSRF(t, func() string {
		// Follow redirect to fetch active session CSRF.
		dest := res.Header.Get("Location")
		if dest == "" {
			dest = "/_sysadmin"
		}
		g, _ := client.Get(tsURL + dest)
		return readBodyStr(g)
	}())
}

func createUserViaInviteE2E(t *testing.T, ctx context.Context, srv *server.Server, adminClient *http.Client, adminCSRF, tsURL, username, password, role string) *http.Client {
	t.Helper()
	_, _ = adminClient.PostForm(tsURL+"/_sysadmin/users/settings", url.Values{
		"_csrf":             {adminCSRF},
		"registration_mode": {domain.RegModeInvite},
	})
	invRes, err := adminClient.PostForm(tsURL+"/_sysadmin/invites/create", url.Values{
		"_csrf":     {adminCSRF},
		"role":      {role},
		"ttl_hours": {"24"},
	})
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}
	invHTML := readBodyStr(invRes)
	invRe := regexp.MustCompile(`<code>([0-9A-F]{5}-[0-9A-F]{5}-[0-9A-F]{5})</code>`)
	m := invRe.FindStringSubmatch(invHTML)
	if len(m) != 2 {
		t.Fatalf("missing invite code for %s in %s", username, invHTML)
	}

	uClient := newNoRedirectCookieClient()
	rgGet, _ := uClient.Get(tsURL + "/register")
	rgCSRF := extractCSRF(t, readBodyStr(rgGet))
	rgPost, _ := uClient.PostForm(tsURL+"/register", url.Values{
		"_csrf":       {rgCSRF},
		"invite_code": {m[1]},
		"username":    {username},
		"password":    {password},
	})
	assertOKHTML(t, rgPost, http.StatusOK, username)
	_ = srv
	_ = ctx
	return uClient
}

func extractUserCSRF(t *testing.T, client *http.Client, tsURL string) string {
	t.Helper()
	res, err := client.Get(tsURL + "/me")
	if err != nil {
		t.Fatalf("GET /me: %v", err)
	}
	body := readBodyStr(res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /me expected 200, got %d; body:\n%s", res.StatusCode, body)
	}
	return extractCSRF(t, body)
}

func extractIDFromLocation(t *testing.T, loc, pattern string) int64 {
	t.Helper()
	re := regexp.MustCompile(pattern)
	m := re.FindStringSubmatch(loc)
	if len(m) != 2 {
		t.Fatalf("expected ID matching %s in %q", pattern, loc)
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || id <= 0 {
		t.Fatalf("parse ID %q: %v", m[1], err)
	}
	return id
}

func TestModerationFullWorkflowVisibilityIDORAutoTrustAndReportsE2E(t *testing.T) {
	ctx := context.Background()
	db, srv, ts, bus := setupModerationServerE2E(t, "community")
	settingsRepo := sqlite.NewSettingsRepo(db)

	adminClient, adminCSRF := loginAdminPanelE2E(t, ts.URL, "rootadm", "RootOperator!2026")
	authorA := createUserViaInviteE2E(t, ctx, srv, adminClient, adminCSRF, ts.URL, "authora", "AuthorAPass!2026", rbac.RoleAuthor)
	authorB := createUserViaInviteE2E(t, ctx, srv, adminClient, adminCSRF, ts.URL, "authorb", "AuthorBPass!2026", rbac.RoleAuthor)
	modClientCreated := createUserViaInviteE2E(t, ctx, srv, adminClient, adminCSRF, ts.URL, "modnick", "ModNickPass!2026", rbac.RoleModerator)
	_ = modClientCreated
	readerClient := createUserViaInviteE2E(t, ctx, srv, adminClient, adminCSRF, ts.URL, "readerx", "ReaderXPass!2026", rbac.RoleReader)

	// 1. Moderator signs into /_sysadmin -> redirected/served /_sysadmin/moderation; blocked (403) from roles/settings/modules/users/mod settings!
	modAdmin, modCSRF := loginAdminPanelE2E(t, ts.URL, "modnick", "ModNickPass!2026")
	modQueueRes, _ := modAdmin.Get(ts.URL + "/_sysadmin/moderation")
	assertOKHTML(t, modQueueRes, http.StatusOK, "QUEUE")

	for _, forbiddenPath := range []string{"/_sysadmin/roles", "/_sysadmin/settings", "/_sysadmin/modules", "/_sysadmin/users"} {
		res, _ := modAdmin.Get(ts.URL + forbiddenPath)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("moderator GET %s expected 403, got %d", forbiddenPath, res.StatusCode)
		}
	}
	modSetPost, _ := modAdmin.PostForm(ts.URL+"/_sysadmin/moderation/settings", url.Values{"_csrf": {modCSRF}, "mod_max_links": {"5"}})
	_ = modSetPost.Body.Close()
	if modSetPost.StatusCode != http.StatusForbidden {
		t.Fatalf("moderator POST /_sysadmin/moderation/settings expected 403, got %d", modSetPost.StatusCode)
	}

	// 2. Author A cannot publish directly (403); saves draft, submits for review.
	aCSRF := extractUserCSRF(t, authorA, ts.URL)
	directPostRes, _ := authorA.PostForm(ts.URL+"/me/posts/save", url.Values{
		"_csrf":   {aCSRF},
		"title":   {"Blocked Direct Publish"},
		"slug":    {"blocked-direct"},
		"body_md": {"Should return 403"},
		"intent":  {"publish"},
	})
	_ = directPostRes.Body.Close()
	if directPostRes.StatusCode != http.StatusForbidden {
		t.Fatalf("author direct publish expected 403, got %d", directPostRes.StatusCode)
	}

	saveDraftRes, _ := authorA.PostForm(ts.URL+"/me/posts/save", url.Values{
		"_csrf":   {aCSRF},
		"title":   {"Community Guide Draft"},
		"slug":    {"community-guide-draft"},
		"body_md": {"Initial body with [link](https://example.com) and safe text."},
		"tags":    {"go, community"},
		"intent":  {"submit"},
	})
	_ = saveDraftRes.Body.Close()
	if saveDraftRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("author submit post expected 303, got %d", saveDraftRes.StatusCode)
	}
	postID := extractIDFromLocation(t, saveDraftRes.Header.Get("Location"), `/me/posts/(\d+)/edit`)

	// 3. Unpublished pending post is HIDDEN (404) to guests & absent from /datalogs, ?q=, /sitemap.xml, /rss.xml, /atom.xml, /llms.txt!
	_ = settingsRepo.Set(ctx, "seo_llms_txt_enabled", "true")
	for _, pubURL := range []string{
		"/datalogs/community-guide-draft",
		"/datalogs",
		"/datalogs?q=Community",
		"/sitemap.xml",
		"/rss.xml",
		"/atom.xml",
		"/llms.txt",
		"/og/community-guide-draft.png",
	} {
		gRes, _ := http.Get(ts.URL + pubURL)
		gBody := readBodyStr(gRes)
		if strings.HasPrefix(pubURL, "/datalogs/community-guide-draft") || strings.HasPrefix(pubURL, "/og/") {
			if gRes.StatusCode != http.StatusNotFound {
				t.Fatalf("guest GET %s on pending post expected 404, got %d", pubURL, gRes.StatusCode)
			}
		} else if strings.Contains(gBody, "community-guide-draft") || strings.Contains(gBody, "Community Guide Draft") {
			t.Fatalf("pending post leaked into %s", pubURL)
		}
	}

	// Author A preview works with X-Robots-Tag: noindex, nofollow.
	prevRes, _ := authorA.Get(ts.URL + "/me/posts/" + strconv.FormatInt(postID, 10) + "/preview")
	prevHTML := assertOKHTML(t, prevRes, http.StatusOK, "Community Guide Draft")
	if prevRes.Header.Get("X-Robots-Tag") != "noindex, nofollow" || !strings.Contains(prevHTML, `noindex`) {
		t.Fatalf("author preview missing noindex header/meta")
	}

	// IDOR: Author B cannot view edit or preview of Author A's post (returns 404).
	bCSRF := extractUserCSRF(t, authorB, ts.URL)
	for _, idorGet := range []string{
		"/me/posts/" + strconv.FormatInt(postID, 10) + "/edit",
		"/me/posts/" + strconv.FormatInt(postID, 10) + "/preview",
	} {
		r, _ := authorB.Get(ts.URL + idorGet)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("IDOR GET %s expected 404, got %d", idorGet, r.StatusCode)
		}
	}
	idorSubRes, _ := authorB.PostForm(ts.URL+"/me/posts/"+strconv.FormatInt(postID, 10)+"/submit", url.Values{"_csrf": {bCSRF}})
	_ = idorSubRes.Body.Close()
	if idorSubRes.StatusCode != http.StatusNotFound {
		t.Fatalf("IDOR POST submit foreign post expected 404, got %d", idorSubRes.StatusCode)
	}

	// 4. Moderator requests changes (with feedback comment), author sees feedback in /me, edits & resubmits, moderator approves!
	subs, err := srv.ModerationService().ListSubmissions(ctx, &domain.User{ID: 1, Username: "rootadm", Status: domain.UserStatusActive}, domain.ModerationSubmissionFilter{Status: domain.ModStatusPending})
	if err != nil || len(subs) == 0 {
		t.Fatalf("expected pending submission in queue, err=%v subs=%+v", err, subs)
	}
	subIDStr := strconv.FormatInt(subs[0].ID, 10)

	chgRes, _ := modAdmin.PostForm(ts.URL+"/_sysadmin/moderation/"+subIDStr+"/changes", url.Values{
		"_csrf":   {modCSRF},
		"comment": {"Please expand intro paragraph"},
	})
	_ = chgRes.Body.Close()

	// Author A sees moderator feedback in /me dashboard!
	meAfterChg, _ := authorA.Get(ts.URL + "/me")
	assertOKHTML(t, meAfterChg, http.StatusOK, "Please expand intro paragraph")

	// Author A updates & resubmits, then Moderator approves!
	_, _ = authorA.PostForm(ts.URL+"/me/posts/save", url.Values{
		"_csrf":   {aCSRF},
		"id":      {strconv.FormatInt(postID, 10)},
		"title":   {"Community Guide Final"},
		"slug":    {"community-guide-draft"},
		"body_md": {"Expanded introduction with verified technical examples."},
		"tags":    {"go, community"},
		"intent":  {"submit"},
	})
	appRes, _ := modAdmin.PostForm(ts.URL+"/_sysadmin/moderation/"+subIDStr+"/approve", url.Values{
		"_csrf":   {modCSRF},
		"comment": {"Approved cleanly"},
	})
	_ = appRes.Body.Close()

	// Verified badge & content now live on public page and in sitemap.xml + rss.xml!
	pubArtRes, _ := http.Get(ts.URL + "/datalogs/community-guide-draft")
	assertOKHTML(t, pubArtRes, http.StatusOK, "Verified by moderator")
	smRes, _ := http.Get(ts.URL + "/sitemap.xml")
	assertOKHTML(t, smRes, http.StatusOK, "community-guide-draft")
	rssRes, _ := http.Get(ts.URL + "/rss.xml")
	assertOKHTML(t, rssRes, http.StatusOK, "Community Guide Final")

	// 5. Editing published post by ordinary author stages a revision while public version stays intact until approved!
	stageRes, _ := authorA.PostForm(ts.URL+"/me/posts/save", url.Values{
		"_csrf":   {aCSRF},
		"id":      {strconv.FormatInt(postID, 10)},
		"title":   {"Community Guide Unapproved V2"},
		"slug":    {"community-guide-draft"},
		"body_md": {"Unapproved V2 text."},
		"intent":  {"submit"},
	})
	_ = stageRes.Body.Close()
	stillPubRes, _ := http.Get(ts.URL + "/datalogs/community-guide-draft")
	stillPubHTML := assertOKHTML(t, stillPubRes, http.StatusOK, "Community Guide Final")
	if strings.Contains(stillPubHTML, "Community Guide Unapproved V2") {
		t.Fatal("public article changed before moderator approved staged revision")
	}

	// Enable auto-trust with threshold=2 and approve the staged revision -> Author A becomes promoted!
	adminModSet, _ := adminClient.PostForm(ts.URL+"/_sysadmin/moderation/settings", url.Values{
		"_csrf":                    {adminCSRF},
		"mod_auto_trust_enabled":   {"true"},
		"mod_auto_trust_threshold": {"2"},
		"mod_max_links":            {"10"},
		"mod_show_verified_badge":  {"true"},
		"mod_max_image_kb":         {"5120"},
	})
	_ = adminModSet.Body.Close()

	revSubIDStr := strconv.FormatInt(subs[0].ID, 10)
	pendingAfterRev, _ := srv.ModerationService().ListSubmissions(ctx, &domain.User{ID: 1, Username: "rootadm", Status: domain.UserStatusActive}, domain.ModerationSubmissionFilter{Status: domain.ModStatusPending})
	if len(pendingAfterRev) > 0 {
		revSubIDStr = strconv.FormatInt(pendingAfterRev[0].ID, 10)
	}
	appRevRes, _ := modAdmin.PostForm(ts.URL+"/_sysadmin/moderation/"+revSubIDStr+"/approve", url.Values{"_csrf": {modCSRF}})
	_ = appRevRes.Body.Close()

	updatedPubRes, _ := http.Get(ts.URL + "/datalogs/community-guide-draft")
	assertOKHTML(t, updatedPubRes, http.StatusOK, "Community Guide Unapproved V2")

	// Author A should now be allowed to publish directly!
	promotedPubRes, _ := authorA.PostForm(ts.URL+"/me/posts/save", url.Values{
		"_csrf":   {aCSRF},
		"title":   {"Auto Trusted Post"},
		"slug":    {"auto-trusted-post"},
		"body_md": {"Direct after auto-trust."},
		"intent":  {"publish"},
	})
	_ = promotedPubRes.Body.Close()
	if promotedPubRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("auto-trusted author direct publish expected 303, got %d", promotedPubRes.StatusCode)
	}

	// 6. User complaint + comment EventBus report slot + Hide -> Revert via HTTP!
	rCSRF := extractUserCSRF(t, readerClient, ts.URL)
	repPost, _ := readerClient.PostForm(ts.URL+"/reports", url.Values{
		"_csrf":       {rCSRF},
		"target_type": {domain.ModTargetPost},
		"target_id":   {strconv.FormatInt(postID, 10)},
		"reason_code": {"misinfo"},
		"details":     {"Report for E2E revert check"},
		"return_to":   {"/datalogs/community-guide-draft"},
	})
	_ = repPost.Body.Close()

	eventbus.PublishTyped(bus, eventbus.EventReportCreated, eventbus.ReportEventPayload{
		TargetType:  domain.ModTargetComment,
		TargetID:    1234,
		TargetLabel: "comment #1234",
		ReporterID:  2,
		ReasonCode:  "spam",
		Details:     "Comment slot event",
	})
	// Allow background listener goroutine a brief moment to ingest comment report.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		reps, _ := srv.ModerationService().ListReports(ctx, &domain.User{ID: 1, Username: "rootadm", Status: domain.UserStatusActive}, domain.ModerationReportFilter{TargetType: domain.ModTargetComment})
		if len(reps) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	commentReps, _ := srv.ModerationService().ListReports(ctx, &domain.User{ID: 1, Username: "rootadm", Status: domain.UserStatusActive}, domain.ModerationReportFilter{TargetType: domain.ModTargetComment})
	if len(commentReps) == 0 {
		t.Fatal("expected external comment report.created event to enter moderation reports queue")
	}

	allReps, _ := srv.ModerationService().ListReports(ctx, &domain.User{ID: 1, Username: "rootadm", Status: domain.UserStatusActive}, domain.ModerationReportFilter{TargetType: domain.ModTargetPost})
	if len(allReps) == 0 {
		t.Fatal("expected post report in reports list")
	}
	hideRes, _ := modAdmin.PostForm(ts.URL+"/_sysadmin/moderation/reports/"+strconv.FormatInt(allReps[0].ID, 10)+"/action", url.Values{
		"_csrf":       {modCSRF},
		"action_type": {domain.ModActionHide},
		"reason":      {"Temporarily hidden E2E"},
	})
	_ = hideRes.Body.Close()

	hiddenGet, _ := http.Get(ts.URL + "/datalogs/community-guide-draft")
	_ = hiddenGet.Body.Close()
	if hiddenGet.StatusCode != http.StatusNotFound {
		t.Fatalf("hidden post expected 404 publicly, got %d", hiddenGet.StatusCode)
	}

	acts, _ := srv.ModerationService().ListActions(ctx, &domain.User{ID: 1, Username: "rootadm", Status: domain.UserStatusActive}, 10)
	if len(acts) == 0 {
		t.Fatal("expected hide action in moderation_actions")
	}
	revRes, _ := modAdmin.PostForm(ts.URL+"/_sysadmin/moderation/actions/"+strconv.FormatInt(acts[0].ID, 10)+"/revert", url.Values{
		"_csrf":  {modCSRF},
		"reason": {"Restored E2E"},
	})
	_ = revRes.Body.Close()

	restoredGet, _ := http.Get(ts.URL + "/datalogs/community-guide-draft")
	assertOKHTML(t, restoredGet, http.StatusOK, "Community Guide Unapproved V2")

	// 7. Disabling constructs optional dep hides projects section in /me and returns 404 on /me/projects/*.
	if _, err := srv.Registry().Disable(ctx, "constructs", false); err != nil {
		t.Fatalf("disable constructs: %v", err)
	}
	meNoConstructs, _ := authorA.Get(ts.URL + "/me")
	meBody := readBodyStr(meNoConstructs)
	if strings.Contains(meBody, "/me/projects/new") {
		t.Fatal("/me must hide MY PROJECTS when constructs module is disabled")
	}
	projNewDisabled, _ := authorA.Get(ts.URL + "/me/projects/new")
	_ = projNewDisabled.Body.Close()
	if projNewDisabled.StatusCode != http.StatusNotFound {
		t.Fatalf("/me/projects/new with constructs disabled expected 404, got %d", projNewDisabled.StatusCode)
	}

	// 8. Disabling moderation returns uniform 404 across queue, /me/posts/*, /reports while keeping DB rows intact.
	if _, err := srv.Registry().Disable(ctx, "moderation", true); err != nil {
		t.Fatalf("disable moderation: %v", err)
	}
	for _, disabledPath := range []string{"/_sysadmin/moderation", "/me/posts/new", "/me/projects/new"} {
		r, _ := modAdmin.Get(ts.URL + disabledPath)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("disabled moderation GET %s expected 404, got %d", disabledPath, r.StatusCode)
		}
	}
	var savedSubCount int
	_ = db.SQL().QueryRowContext(ctx, "SELECT COUNT(*) FROM moderation_submissions").Scan(&savedSubCount)
	if savedSubCount == 0 {
		t.Fatal("disabling moderation must preserve moderation_submissions rows")
	}
}
