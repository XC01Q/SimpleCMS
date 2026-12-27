package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// SetupHandler handles the first-run installation wizard (/setup).
type SetupHandler struct {
	renderer      *TemplateRenderer
	setup         *cms.SetupService
	media         *cms.MediaService
	csrf          *auth.CSRFManager
	turnstile     *turnstile.Service
	registry      *module.Registry
	defaultDBPath string
	onComplete    func(context.Context, cms.SetupInput)
}

// NewSetupHandler creates a SetupHandler.
func NewSetupHandler(renderer *TemplateRenderer, setup *cms.SetupService, media *cms.MediaService, csrf *auth.CSRFManager, ts *turnstile.Service) *SetupHandler {
	return &SetupHandler{
		renderer:  renderer,
		setup:     setup,
		media:     media,
		csrf:      csrf,
		turnstile: ts,
	}
}

// SetDefaultDBPath installs the fallback SQLite path for POST /setup/test-db.
func (h *SetupHandler) SetDefaultDBPath(p string) {
	h.defaultDBPath = strings.TrimSpace(p)
}

// SetOnComplete installs a callback invoked after /setup finishes (e.g. to update runtime admin_path/conceal).
func (h *SetupHandler) SetOnComplete(fn func(context.Context, cms.SetupInput)) {
	h.onComplete = fn
}

// SetRegistry attaches the module registry so /setup applies selected presets immediately.
func (h *SetupHandler) SetRegistry(reg *module.Registry) {
	h.registry = reg
}

// HandleGet renders the setup wizard form with a signed CSRF token.
func (h *SetupHandler) HandleGet(w http.ResponseWriter, r *http.Request) {
	tok, err := h.csrf.GenerateToken()
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if err := h.csrf.SetFormCookie(r.Context(), w, tok); err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	uiLang := i18n.ResolveLang(r, "en")
	sc := SiteContext{
		SiteName:           "SimpleCMS",
		SiteLang:           uiLang,
		AdminLang:          uiLang,
		Lang:               uiLang,
		LangUpper:          strings.ToUpper(uiLang),
		LangNative:         i18n.NativeName(uiLang),
		SupportedLanguages: i18n.SupportedLanguages,
		DefaultTheme:       "gnome-dark",
		Themes:             cms.Themes(),
		DefaultAnimations:  "on",
		DefaultBackground:  "generative",
		ModI18n:            true,
		ModBackground:      true,
		ModBackups:         true,
	}
	if h.turnstile != nil {
		tsCfg := h.turnstile.PublicConfig(r.Context(), "setup")
		sc.TurnstileAnyEnabled = h.turnstile.IsAnyEnabled(r.Context())
		sc.TurnstileEnabled = tsCfg.Enabled
		sc.TurnstileSiteKey = tsCfg.SiteKey
		sc.TurnstileWidgetMode = tsCfg.WidgetMode
	}

	defPreset := module.DefaultPreset
	if h.registry != nil {
		defPreset = h.registry.ActivePreset()
	}

	data := PageViewData{
		SiteContext:     sc,
		PageTitle:       "Setup Wizard",
		PageDescription: "Initialize SimpleCMS Node",
		IsSetupPage:     true,
		CSRFToken:       tok,
		Form: cms.SetupInput{
			SiteLang:             uiLang,
			AdminLang:            uiLang,
			DefaultTheme:         "gnome-dark",
			Preset:               defPreset,
			RegistrationMode:     domain.RegModeClosed,
			FeatureDatalogs:      true,
			FeatureConstructs:    true,
			FeatureCLI:           true,
			FeatureTelemetry:     true,
			FeatureAnalytics:     true,
			BackupScheduleHours:  0,
			BackupRetentionCount: 7,
			DBEngine:             string(database.EngineSQLite),
			DBTLS:                "prefer",
		},
	}
	h.renderer.RenderPage(w, http.StatusOK, "setup.html", data)
}

// HandlePost validates CSRF, uploads optional media, completes setup, and locks /setup*.
func (h *SetupHandler) HandlePost(w http.ResponseWriter, r *http.Request) {
	if h.setup != nil {
		if installed, err := h.setup.IsInstalled(r.Context()); err == nil && installed {
			http.NotFound(w, r)
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	// #nosec G120 -- request body bounded by MaxBytesReader above
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		h.renderError(w, r, cms.SetupInput{SiteLang: "en", AdminLang: "en", DefaultTheme: "gnome-dark"}, "Invalid multipart form submission")
		return
	}

	if err := h.csrf.VerifyFormToken(r); err != nil {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}

	siteLang := i18n.NormalizeLang(r.FormValue("site_lang"))
	adminLang := i18n.NormalizeLang(fallbackStr(r.FormValue("admin_lang"), siteLang))
	schedHours, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("backup_schedule_hours")))
	retCount, retErr := strconv.Atoi(strings.TrimSpace(r.FormValue("backup_retention_count")))
	if retErr != nil {
		retCount = 7
	}
	dbPort, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("db_port")))
	input := cms.SetupInput{
		SiteName:             r.FormValue("site_name"),
		SiteDomain:           r.FormValue("site_domain"),
		SiteSubtitle:         r.FormValue("site_subtitle"),
		SiteLang:             siteLang,
		AdminLang:            adminLang,
		DefaultTheme:         r.FormValue("default_theme"),
		OwnerName:            r.FormValue("owner_name"),
		OwnerRole:            r.FormValue("owner_role"),
		OwnerBio:             r.FormValue("owner_bio"),
		AdminUser:            r.FormValue("admin_user"),
		AdminPass:            r.FormValue("admin_pass"),
		Preset:               strings.TrimSpace(r.FormValue("preset")),
		RegistrationMode:     strings.TrimSpace(r.FormValue("registration_mode")),
		FeatureDatalogs:      r.FormValue("feature_datalogs") == "true",
		FeatureConstructs:    r.FormValue("feature_constructs") == "true",
		FeatureCLI:           r.FormValue("feature_cli") == "true",
		FeatureTelemetry:     r.FormValue("feature_telemetry") == "true",
		FeatureAnalytics:     r.FormValue("feature_analytics") == "true",
		AdminPath:            strings.TrimSpace(r.FormValue("admin_path")),
		AdminConceal:         r.FormValue("admin_conceal") == "true" || r.FormValue("admin_conceal") == "on",
		BackupScheduleHours:  schedHours,
		BackupRetentionCount: retCount,
		DBEngine:             strings.TrimSpace(r.FormValue("db_engine")),
		DBHost:               strings.TrimSpace(r.FormValue("db_host")),
		DBPort:               dbPort,
		DBName:               strings.TrimSpace(r.FormValue("db_name")),
		DBUser:               strings.TrimSpace(r.FormValue("db_user")),
		DBPassword:           r.FormValue("db_password"),
		DBTLS:                strings.TrimSpace(r.FormValue("db_tls")),
	}
	if input.Preset != "" && h.registry != nil {
		if p, ok := module.GetPreset(input.Preset); ok {
			has := func(target string) bool {
				for _, id := range p.Modules {
					if id == target {
						return true
					}
				}
				return false
			}
			input.FeatureDatalogs = has("datalogs")
			input.FeatureConstructs = has("constructs")
			input.FeatureAnalytics = has("analytics")
		}
	}

	if err := validateSetupInputPreUpload(input); err != nil {
		h.renderError(w, r, input, err.Error())
		return
	}

	// Optional avatar/banner upload with rollback if setup fails.
	var uploadedIDs []string
	cleanupUploads := func() {
		if h.media == nil {
			return
		}
		for _, id := range uploadedIDs {
			_ = h.media.Delete(r.Context(), id)
		}
	}
	if h.media != nil {
		if file, hdr, err := r.FormFile("avatar_file"); err == nil {
			defer file.Close()
			dither := r.FormValue("avatar_dither") == "true"
			m, upErr := h.media.Upload(r.Context(), hdr.Filename, file, dither)
			if upErr != nil {
				h.renderError(w, r, input, "Avatar upload error: "+upErr.Error())
				return
			}
			uploadedIDs = append(uploadedIDs, m.ID)
			input.OwnerAvatarID = m.ID
		}
		if file, hdr, err := r.FormFile("banner_file"); err == nil {
			defer file.Close()
			m, upErr := h.media.Upload(r.Context(), hdr.Filename, file, false)
			if upErr != nil {
				cleanupUploads()
				h.renderError(w, r, input, "Banner upload error: "+upErr.Error())
				return
			}
			uploadedIDs = append(uploadedIDs, m.ID)
			input.OwnerBannerID = m.ID
		}
	}

	if err := h.setup.CompleteSetup(r.Context(), input); err != nil {
		cleanupUploads()
		if errors.Is(err, domain.ErrLocked) {
			http.NotFound(w, r)
			return
		}
		h.renderError(w, r, input, err.Error())
		return
	}
	if h.registry != nil {
		if input.Preset != "" {
			_ = h.registry.ApplyPreset(r.Context(), input.Preset)
		} else {
			_ = h.registry.SyncModuleStates(r.Context(), map[string]bool{
				"datalogs":   input.FeatureDatalogs,
				"constructs": input.FeatureConstructs,
				"analytics":  input.FeatureAnalytics,
			})
		}
	}

	// Run onComplete after preset/module sync so runtime admin route and RBAC permissions
	// reflect newly enabled modules on fresh community/full installs.
	if h.onComplete != nil {
		h.onComplete(r.Context(), input)
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// HandleTestDB validates a CSRF-protected database connection test during /setup.
// Returns {"ok":true} or {"ok":false,"error":"..."} without leaking credentials or internal error details.
func (h *SetupHandler) HandleTestDB(w http.ResponseWriter, r *http.Request) {
	if h.setup != nil {
		if installed, err := h.setup.IsInstalled(r.Context()); err == nil && installed {
			http.NotFound(w, r)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	if err := h.csrf.VerifyFormToken(r); err != nil {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Invalid CSRF token"})
		return
	}

	var (
		engineStr = strings.TrimSpace(r.FormValue("db_engine"))
		dbPath    = strings.TrimSpace(r.FormValue("db_path"))
		host      = strings.TrimSpace(r.FormValue("db_host"))
		portStr   = strings.TrimSpace(r.FormValue("db_port"))
		name      = strings.TrimSpace(r.FormValue("db_name"))
		user      = strings.TrimSpace(r.FormValue("db_user"))
		password  = r.FormValue("db_password")
		tlsMode   = strings.TrimSpace(r.FormValue("db_tls"))
	)
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var body struct {
			DBEngine   string `json:"db_engine"`
			DBPath     string `json:"db_path"`
			DBHost     string `json:"db_host"`
			DBPort     int    `json:"db_port"`
			DBName     string `json:"db_name"`
			DBUser     string `json:"db_user"`
			DBPassword string `json:"db_password"`
			DBTLS      string `json:"db_tls"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Invalid JSON payload"})
			return
		}
		engineStr = strings.TrimSpace(body.DBEngine)
		dbPath = strings.TrimSpace(body.DBPath)
		host = strings.TrimSpace(body.DBHost)
		if body.DBPort > 0 {
			portStr = strconv.Itoa(body.DBPort)
		}
		name = strings.TrimSpace(body.DBName)
		user = strings.TrimSpace(body.DBUser)
		password = body.DBPassword
		tlsMode = strings.TrimSpace(body.DBTLS)
	}

	port, _ := strconv.Atoi(portStr)
	engine := database.NormalizeEngine(engineStr)
	var cleanupProbePath string
	switch engine {
	case database.EngineSQLite:
		safePath, createdProbe, err := h.resolveAllowedSQLiteProbePath(dbPath)
		if err != nil {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "SQLite database path is not permitted"})
			return
		}
		dbPath = safePath
		cleanupProbePath = createdProbe
	case database.EnginePostgres, database.EngineMySQL:
		if !isSafeDBHost(host) {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Invalid database host"})
			return
		}
	}

	cfg := database.Config{
		Engine:   engine,
		Path:     dbPath,
		Host:     host,
		Port:     port,
		Name:     name,
		User:     user,
		Password: password,
		TLS:      tlsMode,
	}
	if err := cfg.Validate(); err != nil {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Database configuration is invalid"})
		return
	}

	testCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	testErr := database.TestConnection(testCtx, cfg)
	if cleanupProbePath != "" {
		// #nosec G703 -- cleanupProbePath is returned by resolveAllowedSQLiteProbePath (direct non-symlink sibling of defaultDBPath).
		_ = os.Remove(cleanupProbePath)
		// #nosec G703 -- WAL sidecar of validated cleanupProbePath.
		_ = os.Remove(cleanupProbePath + "-wal")
		// #nosec G703 -- SHM sidecar of validated cleanupProbePath.
		_ = os.Remove(cleanupProbePath + "-shm")
	}
	if testErr != nil {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Unable to connect to database"})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func validateSetupInputPreUpload(input cms.SetupInput) error {
	if _, err := domain.ValidateRequiredText("site_name", input.SiteName, domain.MaxSiteNameLen); err != nil {
		return err
	}
	if _, err := domain.ValidateOptionalText("site_domain", input.SiteDomain, domain.MaxSiteDomainLen); err != nil {
		return err
	}
	if _, err := domain.ValidateOptionalText("site_subtitle", input.SiteSubtitle, domain.MaxSiteSubtitleLen); err != nil {
		return err
	}
	if _, err := domain.ValidateOptionalText("owner_name", input.OwnerName, domain.MaxOwnerNameLen); err != nil {
		return err
	}
	if _, err := domain.ValidateOptionalText("owner_role", input.OwnerRole, domain.MaxOwnerRoleLen); err != nil {
		return err
	}
	if _, err := domain.ValidateOptionalText("owner_bio", input.OwnerBio, domain.MaxOwnerBioLen); err != nil {
		return err
	}
	if len(strings.TrimSpace(input.AdminUser)) < 3 {
		return fmt.Errorf("%w: admin username must be at least 3 characters", domain.ErrValidation)
	}
	if err := auth.ValidatePasswordStrength(input.AdminPass); err != nil {
		return err
	}
	if input.DefaultTheme != "" && !cms.IsValidTheme(strings.TrimSpace(input.DefaultTheme)) {
		return fmt.Errorf("%w: invalid theme %q", domain.ErrValidation, input.DefaultTheme)
	}
	if input.Preset != "" {
		switch strings.ToLower(strings.TrimSpace(input.Preset)) {
		case "minimal", "blog", "community", "full":
		default:
			return fmt.Errorf("%w: invalid preset %q", domain.ErrValidation, input.Preset)
		}
	}
	if ap := strings.TrimSpace(input.AdminPath); ap != "" {
		if _, err := config.ValidateAdminPath(ap); err != nil {
			return fmt.Errorf("%w: %v", domain.ErrValidation, err)
		}
	}
	dbEngine := database.NormalizeEngine(input.DBEngine)
	switch dbEngine {
	case database.EngineSQLite, database.EnginePostgres, database.EngineMySQL:
	default:
		return fmt.Errorf("%w: unsupported database engine %q", domain.ErrValidation, input.DBEngine)
	}
	if dbEngine != database.EngineSQLite {
		dbCfg := database.Config{
			Engine:   dbEngine,
			Host:     strings.TrimSpace(input.DBHost),
			Port:     input.DBPort,
			Name:     strings.TrimSpace(input.DBName),
			User:     strings.TrimSpace(input.DBUser),
			Password: input.DBPassword,
			TLS:      strings.ToLower(strings.TrimSpace(input.DBTLS)),
		}
		if err := dbCfg.Validate(); err != nil {
			return fmt.Errorf("%w: %v", domain.ErrValidation, err)
		}
	}
	return nil
}

func (h *SetupHandler) resolveAllowedSQLiteProbePath(rawPath string) (safePath string, cleanupPath string, err error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		if h.defaultDBPath == "" {
			return ":memory:", "", nil
		}
		p = h.defaultDBPath
	}
	if p == ":memory:" {
		return ":memory:", "", nil
	}
	lower := strings.ToLower(p)
	if strings.HasPrefix(lower, "file:") || strings.Contains(filepath.Base(p), "#") || strings.ContainsAny(p, "?\x00\r\n") || strings.Contains(p, "..") {
		return "", "", errors.New("disallowed sqlite URI or traversal")
	}
	if h.defaultDBPath == "" || h.defaultDBPath == ":memory:" || strings.HasPrefix(strings.ToLower(h.defaultDBPath), "file::memory:") {
		return "", "", errors.New("custom sqlite file paths are disallowed")
	}
	absDefault, err := filepath.Abs(h.defaultDBPath)
	if err != nil {
		return "", "", err
	}
	absTarget, err := filepath.Abs(p)
	if err != nil {
		return "", "", err
	}
	absDefault = filepath.Clean(absDefault)
	absTarget = filepath.Clean(absTarget)
	if absTarget == absDefault {
		return absDefault, "", nil
	}
	// Allow only a direct sibling probe file in the configured data directory (no creating arbitrary dirs).
	if filepath.Dir(absTarget) != filepath.Dir(absDefault) {
		return "", "", errors.New("sqlite path outside configured data directory")
	}
	// #nosec G703 -- absTarget is cleaned and constrained to filepath.Dir(absDefault) above.
	info, statErr := os.Lstat(absTarget)
	if statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return "", "", errors.New("sqlite probe path must be a regular file")
		}
		return absTarget, "", nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return "", "", statErr
	}
	return absTarget, absTarget, nil
}

func isSafeDBHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if strings.Contains(host, "://") || strings.ContainsAny(host, " \t\r\n/\\?#@") {
		return false
	}
	for i := 0; i < len(host); i++ {
		if host[i] < 0x20 || host[i] == 0x7f {
			return false
		}
	}
	return true
}

func (h *SetupHandler) renderError(w http.ResponseWriter, r *http.Request, form cms.SetupInput, errMsg string) {
	// Never echo database or admin passwords back into HTML.
	form.DBPassword = ""
	form.AdminPass = ""
	tok, _ := h.csrf.GenerateToken()
	_ = h.csrf.SetFormCookie(r.Context(), w, tok)
	if form.DefaultTheme == "" {
		form.DefaultTheme = "gnome-dark"
	}
	if form.SiteLang == "" {
		form.SiteLang = "en"
	} else {
		form.SiteLang = i18n.NormalizeLang(form.SiteLang)
	}
	if form.AdminLang == "" {
		form.AdminLang = form.SiteLang
	}

	h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "setup.html", PageViewData{
		SiteContext: SiteContext{
			SiteName:           "SimpleCMS",
			SiteLang:           form.SiteLang,
			AdminLang:          form.AdminLang,
			Lang:               form.SiteLang,
			LangUpper:          strings.ToUpper(form.SiteLang),
			LangNative:         i18n.NativeName(form.SiteLang),
			SupportedLanguages: i18n.SupportedLanguages,
			DefaultTheme:       form.DefaultTheme,
			Themes:             cms.Themes(),
			DefaultAnimations:  "on",
			DefaultBackground:  "generative",
		},
		PageTitle:   "Setup Wizard",
		IsSetupPage: true,
		CSRFToken:   tok,
		Error:       errMsg,
		Form:        form,
	})
}
