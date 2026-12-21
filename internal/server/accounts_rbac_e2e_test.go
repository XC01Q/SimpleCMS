package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
	"github.com/simplecms/simplecms/internal/turnstile"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 130, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode tiny png: %v", err)
	}
	return buf.Bytes()
}

func newNoRedirectCookieClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func readBodyStr(res *http.Response) string {
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return string(b)
}

func assertOKHTML(t *testing.T, res *http.Response, expectedStatus int, mustContain string) string {
	t.Helper()
	b := readBodyStr(res)
	if res.StatusCode != expectedStatus {
		t.Fatalf("expected HTTP %d, got %d; body:\n%s", expectedStatus, res.StatusCode, b)
	}
	if strings.Contains(b, "html/template:") || strings.Contains(b, "template:") {
		t.Fatalf("template execution error leaked into HTML:\n%s", b)
	}
	if mustContain != "" && !strings.Contains(b, mustContain) {
		t.Fatalf("expected %q in response body, got:\n%s", mustContain, b)
	}
	return b
}

func TestAccountsRBACFullLifecycleE2E(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	// Mock Turnstile siteverify server accepting JSON tokens prefixed with "pass-".
	tsVerifySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Response string `json:"response"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		ok := strings.HasPrefix(body.Response, "pass-")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": ok})
	}))
	defer tsVerifySrv.Close()

	srv := server.New(config.Config{
		Addr:             ":0",
		MediaDir:         t.TempDir(),
		BaseURL:          "https://community.example.com",
		Secret:           "accounts-rbac-e2e-master-secret-012345",
		AdminPath:        "/_opsec-gate",
		Preset:           "community",
		AutoSetup:        true,
		AutoAdminUser:    "rootop",
		AutoAdminPass:    "RootOperator!2026",
		AutoSiteName:     "CommunityNode",
		TurnstileSiteKey: "ts-sitekey-test",
		TurnstileSecret:  "ts-secret-test",
	}, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.TurnstileService().SetVerifyURLForTest(tsVerifySrv.URL)

	if err := srv.SetupService().RunHeadlessAutoSetup(ctx, config.Config{
		AutoSetup:     true,
		AutoAdminUser: "rootop",
		AutoAdminPass: "RootOperator!2026",
		AutoSiteName:  "CommunityNode",
		BaseURL:       "https://community.example.com",
	}); err != nil {
		t.Fatalf("headless auto-setup: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Default registration mode is closed.
	regClient := newNoRedirectCookieClient()
	rClosedGet, _ := regClient.Get(ts.URL + "/register")
	closedBody := readBodyStr(rClosedGet)
	if !strings.Contains(closedBody, `name="robots" content="noindex, nofollow"`) || rClosedGet.Header.Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Fatalf("GET /register missing noindex or X-Robots-Tag (%q)", rClosedGet.Header.Get("X-Robots-Tag"))
	}
	var closedCSRF string
	for _, c := range rClosedGet.Cookies() {
		if c.Name == "simplecms_csrf" {
			closedCSRF = strings.SplitN(c.Value, ".", 2)[0]
		}
	}
	resClosedPost, _ := regClient.PostForm(ts.URL+"/register", url.Values{
		"_csrf":    {closedCSRF},
		"username": {"blocked_user"},
		"password": {"UniqueUserPass!2026"},
	})
	_ = resClosedPost.Body.Close()
	if resClosedPost.StatusCode != http.StatusForbidden {
		t.Fatalf("closed registration expected 403, got %d", resClosedPost.StatusCode)
	}

	// 2. Enable Turnstile login mode and verify admin login works at hidden AdminPath.
	_ = srv.TurnstileService().SaveConfig(ctx, "test", turnstile.ModeLogin, turnstile.WidgetManaged, "ts-sitekey-test", "ts-secret-test")
	adminClient := newNoRedirectCookieClient()
	admLoginGet, _ := adminClient.Get(ts.URL + "/_opsec-gate/login")
	admCSRF := extractCSRF(t, readBodyStr(admLoginGet))

	admLoginPost, _ := adminClient.PostForm(ts.URL+"/_opsec-gate/login", url.Values{
		"_csrf":                 {admCSRF},
		"username":              {"rootop"},
		"password":              {"RootOperator!2026"},
		"cf-turnstile-response": {"pass-admin"},
	})
	_ = admLoginPost.Body.Close()
	if admLoginPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin login expected 303, got %d", admLoginPost.StatusCode)
	}

	// Switch registration mode to "invite" and verify /_opsec-gate/users loads.
	admUsersGet, _ := adminClient.Get(ts.URL + "/_opsec-gate/users")
	admUsersHTML := readBodyStr(admUsersGet)
	if admUsersGet.StatusCode != http.StatusOK {
		t.Fatalf("GET /_opsec-gate/users expected 200, got %d", admUsersGet.StatusCode)
	}
	sessCSRF := extractCSRF(t, admUsersHTML)

	resSetMode, _ := adminClient.PostForm(ts.URL+"/_opsec-gate/users/settings", url.Values{
		"_csrf":             {sessCSRF},
		"registration_mode": {domain.RegModeInvite},
	})
	_ = resSetMode.Body.Close()
	if resSetMode.StatusCode != http.StatusSeeOther {
		t.Fatalf("save registration mode expected 303, got %d", resSetMode.StatusCode)
	}

	// Generate a single-use invite for "author" role; capture raw code displayed ONCE.
	resInv, _ := adminClient.PostForm(ts.URL+"/_opsec-gate/invites/create", url.Values{
		"_csrf":     {sessCSRF},
		"role":      {"author"},
		"ttl_hours": {"24"},
	})
	invHTML := readBodyStr(resInv)
	invRe := regexp.MustCompile(`<code>([0-9A-F]{5}-[0-9A-F]{5}-[0-9A-F]{5})</code>`)
	invMatch := invRe.FindStringSubmatch(invHTML)
	if len(invMatch) != 2 {
		t.Fatalf("expected raw invite code in admin response, got HTML:\n%s", invHTML)
	}
	inviteCode := invMatch[1]

	// 3. Test RBAC Admin UI & Self-Lockout guard at /_opsec-gate/roles.
	rolesGet, _ := adminClient.Get(ts.URL + "/_opsec-gate/roles")
	rolesHTML := readBodyStr(rolesGet)
	if rolesGet.StatusCode != http.StatusOK || !strings.Contains(rolesHTML, "role.manage") {
		t.Fatalf("GET /_opsec-gate/roles expected 200 with permissions")
	}
	resSelfLockout, _ := adminClient.PostForm(ts.URL+"/_opsec-gate/roles/admin/update", url.Values{
		"_csrf":       {sessCSRF},
		"permissions": {"post.submit"},
	})
	assertOKHTML(t, resSelfLockout, http.StatusUnprocessableEntity, "role.manage")

	// 4. Visitor registration: missing Turnstile fails; missing CSRF fails; valid invite succeeds and shows 8 recovery codes once.
	userClient := newNoRedirectCookieClient()
	uRegGet, _ := userClient.Get(ts.URL + "/register")
	uRegCSRF := extractCSRF(t, readBodyStr(uRegGet))

	// Missing Turnstile token -> blocked (403/422)
	resNoTS, _ := userClient.PostForm(ts.URL+"/register", url.Values{
		"_csrf":       {uRegCSRF},
		"invite_code": {inviteCode},
		"username":    {"authoralice"},
		"password":    {"AliceStrongPass!2026"},
	})
	_ = resNoTS.Body.Close()
	if resNoTS.StatusCode == http.StatusOK || resNoTS.StatusCode == http.StatusSeeOther {
		t.Fatalf("expected registration without Turnstile token to fail, got %d", resNoTS.StatusCode)
	}

	// Missing CSRF -> 403
	resNoCSRF, _ := userClient.PostForm(ts.URL+"/register", url.Values{
		"invite_code":           {inviteCode},
		"username":              {"authoralice"},
		"password":              {"AliceStrongPass!2026"},
		"cf-turnstile-response": {"pass-csrf-miss"},
	})
	_ = resNoCSRF.Body.Close()
	if resNoCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF on /register, got %d", resNoCSRF.StatusCode)
	}

	// Valid invite registration succeeds cleanly.
	resRegOK, _ := userClient.PostForm(ts.URL+"/register", url.Values{
		"_csrf":                 {uRegCSRF},
		"invite_code":           {inviteCode},
		"username":              {"authoralice"},
		"display_name":          {"Alice Author"},
		"email":                 {"alice@example.com"},
		"password":              {"AliceStrongPass!2026"},
		"cf-turnstile-response": {"pass-reg-ok"},
	})
	meHTML := readBodyStr(resRegOK)
	if resRegOK.StatusCode != http.StatusOK {
		t.Fatalf("valid registration expected 200, got %d", resRegOK.StatusCode)
	}
	if cc := resRegOK.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on recovery codes response, got %q", cc)
	}
	recRe := regexp.MustCompile(`<code>([0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4})</code>`)
	recMatches := recRe.FindAllStringSubmatch(meHTML, -1)
	if len(recMatches) != 8 {
		t.Fatalf("expected 8 single-use recovery codes, found %d", len(recMatches))
	}
	recoveryCode1 := recMatches[0][1]

	// Invite cannot be reused!
	user2Client := newNoRedirectCookieClient()
	u2RegGet, _ := user2Client.Get(ts.URL + "/register")
	u2CSRF := extractCSRF(t, readBodyStr(u2RegGet))
	resInvReplay, _ := user2Client.PostForm(ts.URL+"/register", url.Values{
		"_csrf":                 {u2CSRF},
		"invite_code":           {inviteCode},
		"username":              {"bob_replay"},
		"password":              {"BobStrongPass!2026"},
		"cf-turnstile-response": {"pass-replay"},
	})
	assertOKHTML(t, resInvReplay, http.StatusUnprocessableEntity, "")

	// 5. Verify user login page NEVER leaks AdminPath, and user session CANNOT enter AdminPath!
	loginPageGet, _ := userClient.Get(ts.URL + "/login")
	loginHTML := readBodyStr(loginPageGet)
	if strings.Contains(loginHTML, "_opsec-gate") {
		t.Fatal("user /login HTML leaked custom AdminPath _opsec-gate!")
	}
	if loginPageGet.Header.Get("X-Robots-Tag") != "noindex, nofollow" || !strings.Contains(loginHTML, `noindex, nofollow`) {
		t.Fatal("GET /login missing noindex/X-Robots-Tag")
	}

	admProbeRes, _ := userClient.Get(ts.URL + "/_opsec-gate")
	_ = admProbeRes.Body.Close()
	if admProbeRes.StatusCode != http.StatusFound || admProbeRes.Header.Get("Location") != "/_opsec-gate/login" {
		t.Fatalf("user session must NOT access admin dashboard: got %d (%s)", admProbeRes.StatusCode, admProbeRes.Header.Get("Location"))
	}
	admRolesProbe, _ := userClient.Get(ts.URL + "/_opsec-gate/roles")
	_ = admRolesProbe.Body.Close()
	if admRolesProbe.StatusCode != http.StatusFound || admRolesProbe.Header.Get("Location") != "/_opsec-gate/login" {
		t.Fatalf("user session must NOT access admin roles: got %d (%s)", admRolesProbe.StatusCode, admRolesProbe.Header.Get("Location"))
	}

	// 6. User /me updates: profile, dithered avatar, privacy toggle, export JSON, password change, logout-all.
	meGet, _ := userClient.Get(ts.URL + "/me")
	mePageHTML := readBodyStr(meGet)
	if meGet.StatusCode != http.StatusOK || meGet.Header.Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Fatalf("GET /me expected 200 + noindex, got %d", meGet.StatusCode)
	}
	meCSRF := extractCSRF(t, mePageHTML)

	resProf, _ := userClient.PostForm(ts.URL+"/me/profile", url.Values{
		"_csrf":        {meCSRF},
		"display_name": {"Alice Updated"},
		"bio":          {"Authoring with RBAC"},
		"lang":         {"en"},
		"theme":        {"blueprint-cyan"},
	})
	_ = resProf.Body.Close()
	if resProf.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /me/profile expected 303, got %d", resProf.StatusCode)
	}

	// Avatar upload through dither pipeline.
	var avBuf bytes.Buffer
	avMW := multipart.NewWriter(&avBuf)
	_ = avMW.WriteField("_csrf", meCSRF)
	_ = avMW.WriteField("dither", "true")
	fw, _ := avMW.CreateFormFile("avatar_file", "avatar.png")
	_, _ = fw.Write(makeTinyPNG(t))
	_ = avMW.Close()
	avReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/me/avatar", &avBuf)
	avReq.Header.Set("Content-Type", avMW.FormDataContentType())
	resAv, _ := userClient.Do(avReq)
	_ = resAv.Body.Close()
	if resAv.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /me/avatar expected 303, got %d", resAv.StatusCode)
	}

	// /u/authoralice returns 404 when private, 200 after enabling public_profile.
	uPrivate, _ := http.Get(ts.URL + "/u/authoralice")
	_ = uPrivate.Body.Close()
	if uPrivate.StatusCode != http.StatusNotFound {
		t.Fatalf("private /u/authoralice expected 404, got %d", uPrivate.StatusCode)
	}
	resPrivOn, _ := userClient.PostForm(ts.URL+"/me/privacy", url.Values{
		"_csrf":          {meCSRF},
		"public_profile": {"true"},
	})
	_ = resPrivOn.Body.Close()
	uPub, _ := http.Get(ts.URL + "/u/authoralice")
	uPubBody := readBodyStr(uPub)
	if uPub.StatusCode != http.StatusOK || !strings.Contains(uPubBody, "Alice Updated") {
		t.Fatalf("public /u/authoralice expected 200 with display name, got %d", uPub.StatusCode)
	}

	// Verify /me/export returns JSON with email and zero password hash.
	expRes, _ := userClient.Get(ts.URL + "/me/export")
	expBody := readBodyStr(expRes)
	if expRes.StatusCode != http.StatusOK || !strings.Contains(expBody, `"email": "alice@example.com"`) || strings.Contains(expBody, "argon2id") {
		t.Fatalf("unexpected JSON export response: status=%d body=%s", expRes.StatusCode, expBody)
	}

	// Verify password change rotates user session and invalidates an older device cookie.
	otherDeviceClient := newNoRedirectCookieClient()
	odGet, _ := otherDeviceClient.Get(ts.URL + "/login")
	odCSRF := extractCSRF(t, readBodyStr(odGet))
	odPost, _ := otherDeviceClient.PostForm(ts.URL+"/login", url.Values{
		"_csrf":                 {odCSRF},
		"username":              {"authoralice"},
		"password":              {"AliceStrongPass!2026"},
		"cf-turnstile-response": {"pass-device2"},
	})
	_ = odPost.Body.Close()
	if odPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("second device login expected 303, got %d", odPost.StatusCode)
	}

	resPassChg, _ := userClient.PostForm(ts.URL+"/me/password", url.Values{
		"_csrf":            {meCSRF},
		"current_password": {"AliceStrongPass!2026"},
		"new_password":     {"AliceRotatedPass!2026"},
	})
	_ = resPassChg.Body.Close()
	if resPassChg.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /me/password expected 303, got %d", resPassChg.StatusCode)
	}

	// Old device cookie is now invalidated -> redirected to /login.
	odMeRes, _ := otherDeviceClient.Get(ts.URL + "/me")
	_ = odMeRes.Body.Close()
	if odMeRes.StatusCode != http.StatusFound {
		t.Fatalf("expected old device session invalidated after password change, got %d", odMeRes.StatusCode)
	}

	// New session works and can log out on all devices.
	meAfterPassGet, _ := userClient.Get(ts.URL + "/me")
	meNewCSRF := extractCSRF(t, readBodyStr(meAfterPassGet))
	resRevAll, _ := userClient.PostForm(ts.URL+"/me/sessions/revoke-all", url.Values{"_csrf": {meNewCSRF}})
	_ = resRevAll.Body.Close()
	if resRevAll.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /me/sessions/revoke-all expected 303, got %d", resRevAll.StatusCode)
	}
	meAfterRevAll, _ := userClient.Get(ts.URL + "/me")
	_ = meAfterRevAll.Body.Close()
	if meAfterRevAll.StatusCode != http.StatusFound {
		t.Fatalf("expected /me to redirect after logout-all, got %d", meAfterRevAll.StatusCode)
	}

	// 7. Single-use recovery code reset works once and replay fails.
	recGet, _ := userClient.Get(ts.URL + "/recover")
	recCSRF := extractCSRF(t, readBodyStr(recGet))
	resRec1, _ := userClient.PostForm(ts.URL+"/recover", url.Values{
		"_csrf":         {recCSRF},
		"username":      {"authoralice"},
		"recovery_code": {recoveryCode1},
		"new_password":  {"AliceRecovered!2026"},
	})
	_ = resRec1.Body.Close()
	if resRec1.StatusCode != http.StatusSeeOther {
		t.Fatalf("recovery reset expected 303, got %d", resRec1.StatusCode)
	}
	// Replay same recovery code fails.
	recGet2, _ := userClient.Get(ts.URL + "/recover")
	recCSRF2 := extractCSRF(t, readBodyStr(recGet2))
	resRecReplay, _ := userClient.PostForm(ts.URL+"/recover", url.Values{
		"_csrf":         {recCSRF2},
		"username":      {"authoralice"},
		"recovery_code": {recoveryCode1},
		"new_password":  {"AliceReplay!2026"},
	})
	assertOKHTML(t, resRecReplay, http.StatusUnprocessableEntity, "")

	// 8. Sitemap never exposes /me, /login, /register, or /recover.
	smRes, _ := http.Get(ts.URL + "/sitemap.xml")
	smBody := readBodyStr(smRes)
	for _, forbidden := range []string{"/me", "/login", "/register", "/recover"} {
		if strings.Contains(smBody, forbidden) {
			t.Fatalf("sitemap.xml leaked private route %q", forbidden)
		}
	}

	// 9. Open registration + IDOR check + account deletion.
	adminClient.CloseIdleConnections()
	_, _ = adminClient.PostForm(ts.URL+"/_opsec-gate/users/settings", url.Values{
		"_csrf":             {sessCSRF},
		"registration_mode": {domain.RegModeOpen},
	})
	userBClient := newNoRedirectCookieClient()
	ubGet, _ := userBClient.Get(ts.URL + "/register")
	ubCSRF := extractCSRF(t, readBodyStr(ubGet))
	_, _ = userBClient.PostForm(ts.URL+"/register", url.Values{
		"_csrf":                 {ubCSRF},
		"username":              {"readerbob"},
		"password":              {"BobUniquePass!2026"},
		"cf-turnstile-response": {"pass-bob-reg"},
	})
	ubMeGet, _ := userBClient.Get(ts.URL + "/me")
	ubMeCSRF := extractCSRF(t, readBodyStr(ubMeGet))

	// Find an active Alice session after logging Alice back in cleanly.
	aliceInGet, _ := userClient.Get(ts.URL + "/login")
	aliceInCSRF := extractCSRF(t, readBodyStr(aliceInGet))
	_, _ = userClient.PostForm(ts.URL+"/login", url.Values{
		"_csrf":                 {aliceInCSRF},
		"username":              {"authoralice"},
		"password":              {"AliceRecovered!2026"},
		"cf-turnstile-response": {"pass-alice-back"},
	})
	aliceCookie := ""
	for _, c := range userClient.Jar.Cookies(mustParseURL(ts.URL)) {
		if c.Name == accounts.UserSessionCookieName {
			aliceCookie = strings.SplitN(c.Value, ".", 2)[0]
		}
	}
	idorRes, _ := userBClient.PostForm(ts.URL+"/me/sessions/"+aliceCookie+"/revoke", url.Values{"_csrf": {ubMeCSRF}})
	_ = idorRes.Body.Close()
	if idorRes.StatusCode != http.StatusNotFound {
		t.Fatalf("IDOR cross-user session revoke expected 404, got %d", idorRes.StatusCode)
	}

	// Alice deletes her own account cleanly.
	aliceMeGet2, _ := userClient.Get(ts.URL + "/me")
	aliceMeCSRF2 := extractCSRF(t, readBodyStr(aliceMeGet2))
	resDel, _ := userClient.PostForm(ts.URL+"/me/delete", url.Values{
		"_csrf":      {aliceMeCSRF2},
		"password":   {"AliceRecovered!2026"},
		"keep_posts": {"true"},
	})
	_ = resDel.Body.Close()
	if resDel.StatusCode != http.StatusSeeOther {
		t.Fatalf("account delete expected 303, got %d", resDel.StatusCode)
	}
}

func TestAccountsAndRBACDisabledReturnsUniform404E2E(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	_ = db.Migrate(ctx)

	bus := eventbus.New()
	defer bus.Close()

	srv := server.New(config.Config{
		Addr:          ":0",
		MediaDir:      t.TempDir(),
		BaseURL:       "https://blog.example.com",
		Preset:        "blog", // neither rbac nor accounts is enabled in blog preset
		AutoSetup:     true,
		AutoAdminUser: "blogadmin",
		AutoAdminPass: "BlogAdminPass!2026",
		AutoSiteName:  "BlogOnly",
	}, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	_ = srv.SetupService().RunHeadlessAutoSetup(ctx, config.Config{
		AutoSetup:     true,
		AutoAdminUser: "blogadmin",
		AutoAdminPass: "BlogAdminPass!2026",
		AutoSiteName:  "BlogOnly",
		BaseURL:       "https://blog.example.com",
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for _, path := range []string{"/login", "/register", "/recover", "/me", "/u/anyone", "/_sysadmin/roles", "/_sysadmin/users"} {
		res, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("disabled module path %s expected 404, got %d", path, res.StatusCode)
		}
	}
}

func mustParseURL(raw string) *url.URL {
	u, _ := url.Parse(raw)
	return u
}
