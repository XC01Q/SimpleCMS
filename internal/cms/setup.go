package cms

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
)

// AllowedThemes lists the 5 built-in Cyber-GNOME themes.
var AllowedThemes = []string{
	"gnome-dark",
	"blueprint-cyan",
	"gits-phosphor",
	"dedsec-crimson",
	"night-city",
}

// IsValidTheme returns true if theme is one of the 5 supported theme names.
func IsValidTheme(theme string) bool {
	for _, t := range AllowedThemes {
		if t == theme {
			return true
		}
	}
	return false
}

// SetupInput represents the configuration submitted during initial setup.
type SetupInput struct {
	SiteName     string
	SiteDomain   string
	SiteSubtitle string
	SiteLang     string
	AdminLang    string
	DefaultTheme string
	Preset       string

	OwnerName     string
	OwnerRole     string
	OwnerBio      string
	OwnerAvatarID string
	OwnerBannerID string

	AdminUser string
	AdminPass string

	FeatureDatalogs   bool
	FeatureConstructs bool
	FeatureCLI        bool
	FeatureTelemetry  bool
	FeatureAnalytics  bool
	RegistrationMode  string

	AdminPath            string
	AdminConceal         bool
	BackupScheduleHours  int
	BackupRetentionCount int

	DBEngine   string
	DBHost     string
	DBPort     int
	DBName     string
	DBUser     string
	DBPassword string `json:"-"`
	DBTLS      string
}

// SetupService manages first-run installation and permanent lock of /setup*.
type SetupService struct {
	settings   domain.SettingsRepository
	users      domain.UserRepository
	mu         sync.Mutex
	installed  atomic.Bool
	onComplete func(context.Context)
}

// SetOnComplete installs an optional callback invoked after initial setup commits the admin user.
func (s *SetupService) SetOnComplete(fn func(context.Context)) {
	s.onComplete = fn
}

// NewSetupService creates a SetupService and loads initial install state if available.
func NewSetupService(ctx context.Context, settings domain.SettingsRepository, users domain.UserRepository) *SetupService {
	s := &SetupService{
		settings: settings,
		users:    users,
	}
	if ok, err := settings.IsInstalled(ctx); err == nil && ok {
		s.installed.Store(true)
	}
	return s
}

// IsInstalled returns true once initial installation has completed.
func (s *SetupService) IsInstalled(ctx context.Context) (bool, error) {
	if s.installed.Load() {
		return true, nil
	}
	ok, err := s.settings.IsInstalled(ctx)
	if err != nil {
		return false, err
	}
	if ok {
		s.installed.Store(true)
	}
	return ok, nil
}

// CompleteSetup validates input, creates the initial admin account, persists settings, and locks setup.
func (s *SetupService) CompleteSetup(ctx context.Context, input SetupInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.installed.Load() {
		return domain.ErrLocked
	}
	if ok, err := s.settings.IsInstalled(ctx); err != nil {
		return err
	} else if ok {
		s.installed.Store(true)
		return domain.ErrLocked
	}

	siteName, err := domain.ValidateRequiredText("site_name", input.SiteName, domain.MaxSiteNameLen)
	if err != nil {
		return err
	}
	input.SiteName = siteName

	siteDomain, err := domain.ValidateOptionalText("site_domain", input.SiteDomain, domain.MaxSiteDomainLen)
	if err != nil {
		return err
	}
	input.SiteDomain = siteDomain

	siteSubtitle, err := domain.ValidateOptionalText("site_subtitle", input.SiteSubtitle, domain.MaxSiteSubtitleLen)
	if err != nil {
		return err
	}
	input.SiteSubtitle = siteSubtitle

	if strings.TrimSpace(input.SiteLang) == "" {
		input.SiteLang = "en"
	} else {
		input.SiteLang = i18n.NormalizeLang(input.SiteLang)
	}
	if strings.TrimSpace(input.AdminLang) == "" {
		input.AdminLang = input.SiteLang
	} else {
		input.AdminLang = i18n.NormalizeLang(input.AdminLang)
	}
	input.DefaultTheme = strings.TrimSpace(input.DefaultTheme)

	ownerName, err := domain.ValidateOptionalText("owner_name", input.OwnerName, domain.MaxOwnerNameLen)
	if err != nil {
		return err
	}
	input.OwnerName = ownerName

	ownerRole, err := domain.ValidateOptionalText("owner_role", input.OwnerRole, domain.MaxOwnerRoleLen)
	if err != nil {
		return err
	}
	input.OwnerRole = ownerRole

	ownerBio, err := domain.ValidateOptionalText("owner_bio", input.OwnerBio, domain.MaxOwnerBioLen)
	if err != nil {
		return err
	}
	input.OwnerBio = ownerBio

	input.AdminUser = strings.TrimSpace(input.AdminUser)

	if input.AdminUser == "" || len(input.AdminUser) < 3 {
		return fmt.Errorf("%w: admin username must be at least 3 characters", domain.ErrValidation)
	}
	if err := auth.ValidatePasswordStrength(input.AdminPass); err != nil {
		return err
	}
	if input.DefaultTheme == "" {
		input.DefaultTheme = "gnome-dark"
	}
	if input.Preset != "" {
		input.Preset = strings.ToLower(strings.TrimSpace(input.Preset))
		switch input.Preset {
		case "minimal", "blog", "community", "full":
		default:
			return fmt.Errorf("%w: invalid preset %q", domain.ErrValidation, input.Preset)
		}
	}
	if !IsValidTheme(input.DefaultTheme) {
		return fmt.Errorf("%w: invalid theme %q", domain.ErrValidation, input.DefaultTheme)
	}
	input.AdminPath = strings.TrimSpace(input.AdminPath)
	if input.AdminPath != "" {
		validatedAdminPath, err := config.ValidateAdminPath(input.AdminPath)
		if err != nil {
			return fmt.Errorf("%w: %v", domain.ErrValidation, err)
		}
		input.AdminPath = validatedAdminPath
	}

	switch input.BackupScheduleHours {
	case 0, 24, 168:
	default:
		input.BackupScheduleHours = 0
	}
	if input.BackupRetentionCount < 0 {
		input.BackupRetentionCount = 0
	} else if input.BackupRetentionCount > 365 {
		input.BackupRetentionCount = 365
	}

	dbEngine := database.NormalizeEngine(input.DBEngine)
	switch dbEngine {
	case database.EngineSQLite, database.EnginePostgres, database.EngineMySQL:
	default:
		return fmt.Errorf("%w: unsupported database engine %q", domain.ErrValidation, input.DBEngine)
	}
	input.DBEngine = string(dbEngine)
	input.DBHost = strings.TrimSpace(input.DBHost)
	input.DBName = strings.TrimSpace(input.DBName)
	input.DBUser = strings.TrimSpace(input.DBUser)
	input.DBTLS = strings.ToLower(strings.TrimSpace(input.DBTLS))

	dbSummary := "sqlite"
	if dbEngine != database.EngineSQLite {
		dbCfg := database.Config{
			Engine:   dbEngine,
			Host:     input.DBHost,
			Port:     input.DBPort,
			Name:     input.DBName,
			User:     input.DBUser,
			Password: input.DBPassword,
			TLS:      input.DBTLS,
		}
		if err := dbCfg.Validate(); err != nil {
			return fmt.Errorf("%w: %v", domain.ErrValidation, err)
		}
		dbSummary = database.RedactedSummary(dbCfg)
	}
	if input.OwnerName == "" {
		input.OwnerName = input.AdminUser
	}

	hash, err := auth.HashPassword(input.AdminPass)
	if err != nil {
		return err
	}

	userCount, err := s.users.Count(ctx)
	if err != nil {
		return err
	}
	if userCount == 0 {
		if err := s.users.Create(ctx, &domain.User{
			Username:     input.AdminUser,
			PasswordHash: hash,
			Role:         "admin",
		}); err != nil {
			return err
		}
	}

	regMode := strings.ToLower(strings.TrimSpace(input.RegistrationMode))
	switch regMode {
	case domain.RegModeInvite, domain.RegModeOpen:
	default:
		regMode = domain.RegModeClosed
	}

	settingsMap := map[string]string{
		"site_name":              input.SiteName,
		"site_domain":            input.SiteDomain,
		"site_subtitle":          input.SiteSubtitle,
		"site_lang":              input.SiteLang,
		"admin_lang":             input.AdminLang,
		"default_theme":          input.DefaultTheme,
		"owner_name":             input.OwnerName,
		"owner_role":             input.OwnerRole,
		"owner_bio":              input.OwnerBio,
		"owner_avatar_id":        strings.TrimSpace(input.OwnerAvatarID),
		"owner_banner_id":        strings.TrimSpace(input.OwnerBannerID),
		"feature_datalogs":       strconv.FormatBool(input.FeatureDatalogs),
		"feature_constructs":     strconv.FormatBool(input.FeatureConstructs),
		"feature_cli":            strconv.FormatBool(input.FeatureCLI),
		"feature_telemetry":      strconv.FormatBool(input.FeatureTelemetry),
		"feature_analytics":      strconv.FormatBool(input.FeatureAnalytics),
		"registration_mode":      regMode,
		"admin_conceal":          strconv.FormatBool(input.AdminConceal),
		"backup_schedule_hours":  strconv.Itoa(input.BackupScheduleHours),
		"backup_retention_count": strconv.Itoa(input.BackupRetentionCount),
		"db_engine":              input.DBEngine,
		"db_summary":             dbSummary,
		"is_installed":           "true",
	}
	if input.AdminPath != "" {
		settingsMap["admin_path"] = input.AdminPath
	}
	if dbEngine != database.EngineSQLite {
		// Never persist DBPassword in plaintext settings or logs.
		settingsMap["db_host"] = input.DBHost
		settingsMap["db_port"] = strconv.Itoa(input.DBPort)
		settingsMap["db_name"] = input.DBName
		settingsMap["db_user"] = input.DBUser
		if input.DBTLS != "" {
			settingsMap["db_tls"] = input.DBTLS
		}
	}
	if input.Preset != "" {
		settingsMap["active_preset"] = input.Preset
	}

	if err := s.settings.SetMany(ctx, settingsMap); err != nil {
		return err
	}

	if s.onComplete != nil {
		s.onComplete(ctx)
	}

	s.installed.Store(true)
	return nil
}

// RunHeadlessAutoSetup performs automated initial setup from environment variables if enabled.
func (s *SetupService) RunHeadlessAutoSetup(ctx context.Context, cfg config.Config) error {
	if !cfg.AutoSetup {
		return nil
	}
	installed, err := s.IsInstalled(ctx)
	if err != nil {
		return err
	}
	if installed {
		return nil
	}
	if cfg.AutoAdminUser == "" || cfg.AutoAdminPass == "" {
		return fmt.Errorf("%w: SIMPLECMS_ADMIN_USER and SIMPLECMS_ADMIN_PASS are required when SIMPLECMS_AUTO_SETUP=true", domain.ErrValidation)
	}
	siteName := cfg.AutoSiteName
	if siteName == "" {
		siteName = "SimpleCMS"
	}

	return s.CompleteSetup(ctx, SetupInput{
		SiteName:          siteName,
		SiteDomain:        cfg.BaseURL,
		SiteSubtitle:      "Cyber-Terminal Node",
		SiteLang:          "en",
		AdminLang:         "en",
		DefaultTheme:      "gnome-dark",
		OwnerName:         cfg.AutoAdminUser,
		OwnerRole:         "Operator",
		AdminUser:         cfg.AutoAdminUser,
		AdminPass:         cfg.AutoAdminPass,
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
		FeatureTelemetry:  true,
		FeatureAnalytics:  true,
	})
}

// SetupGuardMiddleware redirects to /setup before installation and locks /setup* with 404 after installation.
func (s *SetupService) SetupGuardMiddleware(next http.Handler) http.Handler {
	return s.SetupGuardMiddlewareWithNotFound(nil)(next)
}

// SetupGuardMiddlewareWithNotFound delegates post-install /setup* hits to onNotFound so 404 responses match unknown paths.
func (s *SetupService) SetupGuardMiddlewareWithNotFound(onNotFound http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			installed, err := s.IsInstalled(r.Context())
			if err != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}

			isSetupRoute := path == "/setup" || strings.HasPrefix(path, "/setup/")

			if installed {
				if isSetupRoute {
					if onNotFound != nil {
						onNotFound(w, r)
						return
					}
					http.NotFound(w, r)
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			if isSetupRoute || path == "/api/health" || path == "/favicon.ico" || strings.HasPrefix(path, "/static/") || strings.HasPrefix(path, "/media/") {
				next.ServeHTTP(w, r)
				return
			}

			http.Redirect(w, r, "/setup", http.StatusFound)
		})
	}
}
