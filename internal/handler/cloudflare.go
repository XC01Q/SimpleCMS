package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cfapi"
	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/turnstile"
)

const (
	settingCFMode         = "cf_mode"
	settingCFOriginLock   = "cf_origin_lock"
	settingCFTokenEnc     = "cf_api_token_enc"    // #nosec G101 -- setting key name
	settingCFTokenMask    = "cf_api_token_mask"   // #nosec G101 -- setting key name
	settingCFTokenStatus  = "cf_api_token_status" // #nosec G101 -- setting key name
	settingCFZoneID       = "cf_zone_id"
	settingCFAccountID    = "cf_account_id"
)

// CloudflareViewData holds the complete state rendered on /_sysadmin/cloudflare.
type CloudflareViewData struct {
	AdminViewData

	// Block 1: Status
	CFMode          string
	CFOriginLock    bool
	OriginProtected bool
	OriginWarning   string
	VisibleIP       string
	CFRay          string
	CFIPCountry    string
	RangesUpdated  string
	RangesCount    int
	VaultEnabled   bool
	TokenConnected bool
	TokenMask      string
	TokenStatus    string
	TurnstileCfg   turnstile.PublicConfig
	HasStoredTSSec bool

	// Block 2 & 3: Plan / Apply & Capabilities
	SiteDomain   string
	PlanReq      cfapi.PlanRequest
	Plan         *cfapi.PlanResult
	Capabilities *cfapi.Capabilities
	ApplyResults []string

	// One-time secrets (never persisted in DB or logs)
	OneTimeTunnelToken string
	OneTimeTunnelName  string
	OneTimeOriginCert  string
	OneTimeOriginKey   string

	// Block 5: IP Leak Checklist & Audit Log
	IPLeaks []cfapi.IPLeakFinding
	Audits  []domain.AuditEntry
}

// CloudflareHandler manages /_sysadmin/cloudflare status, token vault, Turnstile config, and Plan/Apply.
type CloudflareHandler struct {
	cfg        config.Config
	renderer   *TemplateRenderer
	settings   domain.SettingsRepository
	users      domain.UserRepository
	audit      domain.AuditRepository
	vault      *security.Vault
	cfMgr      *cloudflare.Manager
	turnstile  *turnstile.Service
	apiBaseURL string
	adminPath  string
	modCheck   func(string) bool
	authorizer domain.Authorizer
}

// NewCloudflareHandler creates a CloudflareHandler.
func NewCloudflareHandler(
	cfg config.Config,
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	users domain.UserRepository,
	audit domain.AuditRepository,
	vault *security.Vault,
	cfMgr *cloudflare.Manager,
	ts *turnstile.Service,
) *CloudflareHandler {
	return &CloudflareHandler{
		cfg:       cfg,
		renderer:  renderer,
		settings:  settings,
		users:     users,
		audit:     audit,
		vault:     vault,
		cfMgr:     cfMgr,
		turnstile: ts,
	}
}

// SetAPIBaseURLForTest overrides the Cloudflare API base URL for httptest-backed tests.
func (h *CloudflareHandler) SetAPIBaseURLForTest(baseURL string) {
	h.apiBaseURL = baseURL
}

// SetAdminPath sets the admin route prefix (default "/_sysadmin").
func (h *CloudflareHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches the module enablement callback for admin nav rendering.
func (h *CloudflareHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

// SetAuthorizer installs the RBAC authorizer used for defense-in-depth privilege checks.
func (h *CloudflareHandler) SetAuthorizer(authz domain.Authorizer) {
	h.authorizer = authz
}

func (h *CloudflareHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *CloudflareHandler) newCFClient(token string) (cfapi.Client, error) {
	if h.apiBaseURL != "" {
		return cfapi.NewHTTPClientForTest(token, h.apiBaseURL)
	}
	return cfapi.NewHTTPClient(token), nil
}

func (h *CloudflareHandler) decryptToken(ctx context.Context) (string, error) {
	if h.vault == nil || !h.vault.Enabled() {
		return "", security.ErrVaultDisabled
	}
	enc, err := h.settings.Get(ctx, settingCFTokenEnc)
	if err != nil || enc == "" {
		return "", fmt.Errorf("cloudflare API token is not connected")
	}
	return h.vault.Decrypt(enc)
}

func (h *CloudflareHandler) verifyAdminPassword(ctx context.Context, r *http.Request, password string) (*domain.User, error) {
	_, user := currentSession(r)
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	if h.authorizer != nil && !h.authorizer.Can(ctx, user, "cloudflare.manage", nil) {
		return nil, domain.ErrForbidden
	}
	freshUser, err := h.users.GetByID(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	ok, err := auth.VerifyPassword(password, freshUser.PasswordHash)
	if err != nil || !ok {
		return nil, domain.ErrUnauthorized
	}
	return freshUser, nil
}

func (h *CloudflareHandler) buildViewData(r *http.Request) CloudflareViewData {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	ApplyModuleChecker(&sc, h.modCheck)
	sess, user := currentSession(r)
	sc.CurrentUser = user
	var csrfTok, username string
	if sess != nil {
		csrfTok = sess.CSRFToken
	}
	if user != nil {
		username = user.Username
	}

	all, _ := h.settings.GetAll(ctx)
	snap := h.cfMgr.Snapshot()

	tsCfg := h.turnstile.PublicConfig(ctx, "login")
	audits, _ := h.audit.ListRecent(ctx, 12)

	domainVal := strings.TrimSpace(all["site_domain"])
	if domainVal == "" {
		domainVal = h.cfg.BaseURL
	}

	originProtected := h.cfMgr.IsOriginProtected()
	var originWarning string
	if !originProtected {
		if !snap.OriginLock {
			originWarning = "Cloudflare включён (" + snap.Mode + "), но Origin Lock выключен (SIMPLECMS_CF_ORIGIN_LOCK=false). Origin открыт для прямого доступа!"
		} else if snap.Mode == cloudflare.ModeProxy && !h.cfMgr.HasOriginAuthToken() {
			originWarning = "Включён режим proxy, но не задан SIMPLECMS_SECRET — проверка X-Origin-Auth не работает (fail-closed)!"
		}
	}

	vd := CloudflareViewData{
		AdminViewData: AdminViewData{
			SiteContext: sc,
			HeadSEO:     HeadSEO{RobotsMeta: "noindex, nofollow"},
			PageTitle:   "03 // CLOUDFLARE",
			ActiveNav:   "admin",
			AdminNav:    "cloudflare",
			CSRFToken:   csrfTok,
			Username:    username,
		},
		CFMode:          snap.Mode,
		CFOriginLock:    snap.OriginLock,
		OriginProtected: originProtected,
		OriginWarning:   originWarning,
		VisibleIP:       h.cfMgr.ClientIP(r),
		CFRay:          strings.TrimSpace(r.Header.Get("CF-Ray")),
		CFIPCountry:    strings.TrimSpace(r.Header.Get("CF-IPCountry")),
		RangesUpdated:  snap.LastUpdated.UTC().Format("2006-01-02 15:04 UTC"),
		RangesCount:    snap.RangeCount,
		VaultEnabled:   h.vault != nil && h.vault.Enabled(),
		TokenConnected: all[settingCFTokenEnc] != "",
		TokenMask:      all[settingCFTokenMask],
		TokenStatus:    fallbackStr(all[settingCFTokenStatus], "not_connected"),
		TurnstileCfg:   tsCfg,
		HasStoredTSSec: all[turnstile.SettingSecretEnc] != "",
		SiteDomain:     domainVal,
		PlanReq: cfapi.PlanRequest{
			Domain:              domainVal,
			Mode:                "tunnel",
			ApplyMode:           true,
			ApplySSL:            true,
			ApplyTurnstile:      true,
			TurnstileWidgetMode: tsCfg.WidgetMode,
		},
		Audits: audits,
	}
	return vd
}

// HandlePage renders GET /_sysadmin/cloudflare.
func (h *CloudflareHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	vd := h.buildViewData(r)
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// HandleNetworkUpdate updates runtime cf_mode and cf_origin_lock settings.
func (h *CloudflareHandler) HandleNetworkUpdate(w http.ResponseWriter, r *http.Request) {
	mode := strings.ToLower(strings.TrimSpace(r.FormValue("cf_mode")))
	if mode != cloudflare.ModeOff && mode != cloudflare.ModeProxy && mode != cloudflare.ModeTunnel {
		mode = cloudflare.ModeOff
	}
	originLock := r.FormValue("cf_origin_lock") == "true"

	lockStr := "false"
	if originLock {
		lockStr = "true"
	}
	_ = h.settings.SetMany(r.Context(), map[string]string{
		settingCFMode:       mode,
		settingCFOriginLock: lockStr,
	})
	h.cfMgr.SetConfig(mode, originLock)

	_, user := currentSession(r)
	actor := "admin"
	if user != nil {
		actor = user.Username
	}
	_ = h.audit.Record(r.Context(), &domain.AuditEntry{
		Actor:  actor,
		Action: "cf_network_update",
		Target: "cloudflare",
		Status: "ok",
		Detail: fmt.Sprintf("mode=%s origin_lock=%v", mode, originLock),
	})

	vd := h.buildViewData(r)
	vd.Success = "Cloudflare networking mode updated."
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// HandleRefreshRanges updates Cloudflare edge IP CIDRs.
func (h *CloudflareHandler) HandleRefreshRanges(w http.ResponseWriter, r *http.Request) {
	vd := h.buildViewData(r)
	if err := h.cfMgr.RefreshRanges(r.Context()); err != nil {
		vd.Error = "Failed to refresh Cloudflare IP ranges: " + err.Error()
		h.renderer.RenderPage(w, http.StatusBadGateway, "admin_cloudflare.html", vd)
		return
	}
	vd = h.buildViewData(r)
	vd.Success = "Cloudflare IP ranges refreshed."
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// HandleTokenConnect encrypts and saves the Cloudflare API token after verifying admin password.
func (h *CloudflareHandler) HandleTokenConnect(w http.ResponseWriter, r *http.Request) {
	vd := h.buildViewData(r)
	if h.vault == nil || !h.vault.Enabled() {
		vd.Error = "SIMPLECMS_SECRET (min 16 chars) is required to encrypt and store the Cloudflare API token."
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_cloudflare.html", vd)
		return
	}

	user, err := h.verifyAdminPassword(r.Context(), r, r.FormValue("admin_password"))
	if err != nil {
		vd.Error = "Admin password verification failed."
		h.renderer.RenderPage(w, http.StatusUnauthorized, "admin_cloudflare.html", vd)
		return
	}

	token := strings.TrimSpace(r.FormValue("api_token"))
	if len(token) < 12 {
		vd.Error = "API token appears too short."
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_cloudflare.html", vd)
		return
	}

	enc, err := h.vault.Encrypt(token)
	if err != nil {
		vd.Error = "Encryption failed: " + err.Error()
		h.renderer.RenderPage(w, http.StatusInternalServerError, "admin_cloudflare.html", vd)
		return
	}

	mask := security.MaskTail(token)
	if err := h.settings.SetMany(r.Context(), map[string]string{
		settingCFTokenEnc:    enc,
		settingCFTokenMask:   mask,
		settingCFTokenStatus: "connected_unverified",
	}); err != nil {
		vd.Error = "Failed to save encrypted token."
		h.renderer.RenderPage(w, http.StatusInternalServerError, "admin_cloudflare.html", vd)
		return
	}

	_ = h.audit.Record(r.Context(), &domain.AuditEntry{
		Actor:  user.Username,
		Action: "cf_token_connect",
		Target: "cloudflare",
		Status: "ok",
		Detail: "stored encrypted token " + mask,
	})

	vd = h.buildViewData(r)
	vd.Success = "Cloudflare API token encrypted and saved (" + mask + "). Click [VERIFY] to check token & scopes."
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// HandleTokenVerify checks token validity and probes zone/account capabilities.
func (h *CloudflareHandler) HandleTokenVerify(w http.ResponseWriter, r *http.Request) {
	vd := h.buildViewData(r)
	token, err := h.decryptToken(r.Context())
	if err != nil {
		vd.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_cloudflare.html", vd)
		return
	}

	client, err := h.newCFClient(token)
	if err != nil {
		vd.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusInternalServerError, "admin_cloudflare.html", vd)
		return
	}

	info, err := client.VerifyToken(r.Context())
	if err != nil {
		_ = h.settings.Set(r.Context(), settingCFTokenStatus, "error")
		vd = h.buildViewData(r)
		vd.Error = "Token verification failed: " + err.Error()
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_cloudflare.html", vd)
		return
	}

	statusStr := "active (" + info.Status + ")"
	var caps *cfapi.Capabilities
	if zone, zErr := client.FindZoneByDomain(r.Context(), vd.SiteDomain); zErr == nil && zone != nil {
		_ = h.settings.SetMany(r.Context(), map[string]string{
			settingCFZoneID:    zone.ID,
			settingCFAccountID: zone.Account.ID,
		})
		caps, _ = client.ProbeCapabilities(r.Context(), zone.Account.ID, zone.ID)
	}
	_ = h.settings.Set(r.Context(), settingCFTokenStatus, statusStr)

	_, user := currentSession(r)
	actor := "admin"
	if user != nil {
		actor = user.Username
	}
	_ = h.audit.Record(r.Context(), &domain.AuditEntry{
		Actor:  actor,
		Action: "cf_token_verify",
		Target: "cloudflare",
		Status: "ok",
		Detail: statusStr,
	})

	vd = h.buildViewData(r)
	vd.Capabilities = caps
	vd.Success = "Cloudflare token verified: " + info.Status
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// HandleTokenDisconnect erases the encrypted API token and token-derived secrets locally.
func (h *CloudflareHandler) HandleTokenDisconnect(w http.ResponseWriter, r *http.Request) {
	_ = h.settings.SetMany(r.Context(), map[string]string{
		settingCFTokenEnc:        "",
		settingCFTokenMask:       "",
		settingCFTokenStatus:     "not_connected",
		settingCFZoneID:          "",
		settingCFAccountID:       "",
		turnstile.SettingSecretEnc: "",
		turnstile.SettingMode:      turnstile.ModeOff,
	})

	_, user := currentSession(r)
	actor := "admin"
	if user != nil {
		actor = user.Username
	}
	_ = h.audit.Record(r.Context(), &domain.AuditEntry{
		Actor:  actor,
		Action: "cf_token_disconnect",
		Target: "cloudflare",
		Status: "ok",
		Detail: "erased local encrypted token & secret; remote Cloudflare resources untouched",
	})

	vd := h.buildViewData(r)
	vd.Success = "Disconnected: local encrypted API token and Turnstile secret erased. Existing Cloudflare resources were NOT deleted."
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// HandleTurnstileSave persists Turnstile protection mode, widget mode, sitekey, and encrypted secret.
func (h *CloudflareHandler) HandleTurnstileSave(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	actor := "admin"
	if user != nil {
		actor = user.Username
	}

	err := h.turnstile.SaveConfig(
		r.Context(),
		actor,
		r.FormValue("turnstile_mode"),
		r.FormValue("turnstile_widget_mode"),
		r.FormValue("turnstile_sitekey"),
		r.FormValue("turnstile_secret"),
	)
	vd := h.buildViewData(r)
	if err != nil {
		vd.Error = "Failed to save Turnstile settings: " + err.Error()
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_cloudflare.html", vd)
		return
	}
	vd.Success = "Turnstile settings saved."
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

func parsePlanRequest(r *http.Request, defaultDomain string) cfapi.PlanRequest {
	domainVal := strings.TrimSpace(r.FormValue("domain"))
	if domainVal == "" {
		domainVal = defaultDomain
	}
	mode := strings.ToLower(strings.TrimSpace(r.FormValue("mode")))
	if mode != "proxy" {
		mode = "tunnel"
	}
	return cfapi.PlanRequest{
		Domain:              domainVal,
		Mode:                mode,
		OriginIP:            strings.TrimSpace(r.FormValue("origin_ip")),
		ApplyMode:           r.FormValue("apply_mode") == "true",
		ApplySSL:            r.FormValue("apply_ssl") == "true",
		EnableHSTS:          r.FormValue("enable_hsts") == "true",
		ApplyTurnstile:      r.FormValue("apply_turnstile") == "true",
		TurnstileWidgetMode: r.FormValue("turnstile_widget_mode"),
		ApplyOriginCA:       r.FormValue("apply_origin_ca") == "true",
		ApplyWAF:            r.FormValue("apply_waf") == "true",
	}
}

// HandlePlan runs a strictly read-only dry-run plan and IP leak check.
func (h *CloudflareHandler) HandlePlan(w http.ResponseWriter, r *http.Request) {
	vd := h.buildViewData(r)
	planReq := parsePlanRequest(r, vd.SiteDomain)
	vd.PlanReq = planReq

	token, err := h.decryptToken(r.Context())
	if err != nil {
		vd.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_cloudflare.html", vd)
		return
	}
	client, err := h.newCFClient(token)
	if err != nil {
		vd.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusInternalServerError, "admin_cloudflare.html", vd)
		return
	}

	plan, err := cfapi.BuildPlan(r.Context(), client, planReq)
	if err != nil {
		vd.Error = "Plan failed: " + err.Error()
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_cloudflare.html", vd)
		return
	}

	vd.Plan = plan
	vd.Capabilities = plan.Capabilities
	vd.IPLeaks = plan.IPLeaks
	vd.Success = "Plan generated (dry-run only; no changes made in Cloudflare)."
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// HandleApply requires admin password re-verification and executes only checked, permitted items.
func (h *CloudflareHandler) HandleApply(w http.ResponseWriter, r *http.Request) {
	vd := h.buildViewData(r)
	planReq := parsePlanRequest(r, vd.SiteDomain)
	vd.PlanReq = planReq

	user, err := h.verifyAdminPassword(r.Context(), r, r.FormValue("admin_password"))
	if err != nil {
		vd.Error = "Admin password re-verification failed. No changes applied."
		h.renderer.RenderPage(w, http.StatusUnauthorized, "admin_cloudflare.html", vd)
		return
	}

	token, err := h.decryptToken(r.Context())
	if err != nil {
		vd.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_cloudflare.html", vd)
		return
	}
	client, err := h.newCFClient(token)
	if err != nil {
		vd.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusInternalServerError, "admin_cloudflare.html", vd)
		return
	}

	plan, err := cfapi.BuildPlan(r.Context(), client, planReq)
	if err != nil {
		vd.Error = "Pre-apply inspection failed: " + err.Error()
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_cloudflare.html", vd)
		return
	}
	vd.Capabilities = plan.Capabilities
	vd.IPLeaks = plan.IPLeaks

	var results []string
	var oneTimeTunnelTok, oneTimeTunnelName string
	var oneTimeCert, oneTimeKey string

	if planReq.ApplyMode && planReq.Mode == "tunnel" && plan.Capabilities.TunnelRead && plan.Capabilities.DNSRead {
		tunRes, tErr := cfapi.ApplyTunnel(r.Context(), client, plan.AccountID, plan.Zone.ID, planReq.Domain)
		if tErr != nil {
			results = append(results, "ERROR Tunnel: "+tErr.Error())
		} else {
			oneTimeTunnelTok = tunRes.TunnelToken
			oneTimeTunnelName = tunRes.TunnelName
			results = append(results, fmt.Sprintf("OK Tunnel %s configured -> %s", tunRes.TunnelName, tunRes.CNAME))
			_ = h.settings.Set(r.Context(), settingCFMode, cloudflare.ModeTunnel)
			h.cfMgr.SetConfig(cloudflare.ModeTunnel, vd.CFOriginLock)
		}
	}

	if planReq.ApplyMode && planReq.Mode == "proxy" && plan.Capabilities.DNSRead {
		pRes, pErr := cfapi.ApplyProxy(r.Context(), client, plan.Zone.ID, planReq.Domain, planReq.OriginIP)
		if pErr != nil {
			results = append(results, "ERROR Proxy DNS: "+pErr.Error())
		} else {
			results = append(results, fmt.Sprintf("OK Proxy DNS %s %s -> %s (proxied=true)", pRes.RecordType, pRes.Name, pRes.IP))
			_ = h.settings.Set(r.Context(), settingCFMode, cloudflare.ModeProxy)
			h.cfMgr.SetConfig(cloudflare.ModeProxy, vd.CFOriginLock)
		}
	}

	if planReq.ApplyOriginCA && plan.Capabilities.OriginCA {
		cRes, cErr := cfapi.ApplyOriginCA(r.Context(), client, plan.Zone.Name)
		if cErr != nil {
			results = append(results, "ERROR Origin CA: "+cErr.Error())
		} else {
			oneTimeCert = cRes.CertPEM
			oneTimeKey = cRes.KeyPEM
			results = append(results, fmt.Sprintf("OK Origin CA certificate issued (expires %s; download now — key not stored)", cRes.ExpiresOn))
		}
	}

	if planReq.ApplySSL && plan.Capabilities.SettingsRead {
		strict := planReq.ApplyOriginCA && oneTimeCert != ""
		sRes, sErr := cfapi.ApplySSL(r.Context(), client, plan.Zone.ID, strict, planReq.EnableHSTS)
		if sErr != nil {
			results = append(results, "ERROR SSL/TLS: "+sErr.Error())
		} else {
			results = append(results, fmt.Sprintf("OK SSL/TLS hardened (ssl=%s, always_use_https=on, min_tls=1.2, hsts=%v)", sRes.SSLMode, sRes.HSTSEnabled))
		}
	}

	if planReq.ApplyTurnstile && plan.Capabilities.Turnstile {
		tsRes, tsErr := cfapi.ApplyTurnstile(r.Context(), client, plan.AccountID, plan.Zone.Name, planReq.Domain, planReq.TurnstileWidgetMode)
		if tsErr != nil {
			results = append(results, "ERROR Turnstile: "+tsErr.Error())
		} else {
			if saveErr := h.turnstile.SaveConfig(r.Context(), user.Username, turnstile.ModeLogin, tsRes.Mode, tsRes.SiteKey, tsRes.Secret); saveErr != nil {
				results = append(results, "ERROR saving Turnstile keys: "+saveErr.Error())
			} else {
				results = append(results, fmt.Sprintf("OK Turnstile provisioned (sitekey=%s, login protection active)", tsRes.SiteKey))
			}
		}
	}

	if planReq.ApplyWAF && plan.Capabilities.WAF {
		changed, wErr := cfapi.ApplyAdminWAF(r.Context(), client, plan.Zone.ID)
		if wErr != nil {
			results = append(results, "ERROR WAF /_sysadmin: "+wErr.Error())
		} else if changed {
			results = append(results, "OK WAF managed_challenge rule added for /_sysadmin*")
		} else {
			results = append(results, "OK WAF /_sysadmin* managed_challenge rule already present")
		}
	}

	_ = h.audit.Record(r.Context(), &domain.AuditEntry{
		Actor:  user.Username,
		Action: "cf_auto_apply",
		Target: plan.Zone.Name,
		Status: "ok",
		Detail: fmt.Sprintf("executed %d step(s)", len(results)),
	})

	vd = h.buildViewData(r)
	vd.PlanReq = planReq
	vd.Capabilities = plan.Capabilities
	vd.IPLeaks = plan.IPLeaks
	vd.ApplyResults = results
	vd.OneTimeTunnelToken = oneTimeTunnelTok
	vd.OneTimeTunnelName = oneTimeTunnelName
	vd.OneTimeOriginCert = oneTimeCert
	vd.OneTimeOriginKey = oneTimeKey
	vd.Success = "Cloudflare Apply completed."
	if oneTimeTunnelTok != "" || oneTimeCert != "" || oneTimeKey != "" {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_cloudflare.html", vd)
}

// IsTokenConnected returns true if an encrypted Cloudflare API token and Zone ID are configured.
func (h *CloudflareHandler) IsTokenConnected(ctx context.Context) bool {
	if h.vault == nil || !h.vault.Enabled() {
		return false
	}
	enc, _ := h.settings.Get(ctx, settingCFTokenEnc)
	return strings.TrimSpace(enc) != ""
}

// PurgeURLs purges specific public URLs from Cloudflare CDN cache when a token and zone ID are configured.
func (h *CloudflareHandler) PurgeURLs(ctx context.Context, urls []string) error {
	tok, err := h.decryptToken(ctx)
	if err != nil {
		return err
	}
	zoneID, _ := h.settings.Get(ctx, settingCFZoneID)
	zoneID = strings.TrimSpace(zoneID)
	if zoneID == "" {
		return fmt.Errorf("cloudflare zone ID is not set yet (verify/plan on /_sysadmin/cloudflare first)")
	}
	client, err := h.newCFClient(tok)
	if err != nil {
		return err
	}
	return cfapi.PurgeURLs(ctx, client, zoneID, urls)
}
