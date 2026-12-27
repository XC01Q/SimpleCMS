package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/moderation"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/notifications"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/reactions"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// Version identifies the running SimpleCMS build.
const Version = "1.0.0"

// Server encapsulates the HTTP router, CMS services, middleware chain, and lifecycle management.
type Server struct {
	cfg          config.Config
	db           *sqlite.DB
	bus          *eventbus.Bus
	logger       *slog.Logger
	mux          *http.ServeMux
	httpSrv      *http.Server
	startedAt    time.Time
	workerMu     sync.Mutex
	shuttingDown bool
	bgWG         sync.WaitGroup
	cfPurgeSem   chan struct{}
	workerStop   context.CancelFunc

	settingsRepo      domain.SettingsRepository
	userRepo          domain.UserRepository
	sessionRepo       domain.SessionRepository
	analyticsRepo     domain.AnalyticsRepository
	auditRepo         domain.AuditRepository
	notFoundRepo      domain.NotFoundRepository
	indexNowRepo      domain.IndexNowRepository
	vault             *security.Vault
	cfMgr             *cloudflare.Manager
	turnstileSvc      *turnstile.Service
	cfHandler         *handler.CloudflareHandler
	redirectSvc       *seo.RedirectService
	indexNowSvc       *seo.IndexNowService
	notFoundTrack     *seo.NotFoundTracker
	ogGen             *seo.OGGenerator
	seoAdminH         *handler.SEOAdminHandler
	publicH           *handler.PublicHandler
	rbacRepo          domain.RBACRepository
	rbacSvc           *rbac.Service
	accountsRepo      domain.AccountsRepository
	accountsSvc       *accounts.Service
	rbacAdminH        *handler.RBACAdminHandler
	accountsPubH      *handler.AccountsPublicHandler
	accountsAdmH      *handler.AccountsAdminHandler
	moderationRepo    domain.ModerationRepository
	moderationSvc     *moderation.Service
	moderationAdmH    *handler.ModerationAdminHandler
	moderationAuthH   *handler.ModerationAuthorHandler
	commentsRepo      domain.CommentsRepository
	commentsSvc       *comments.Service
	commentsH         *handler.CommentsHandler
	reactionsRepo     domain.ReactionsRepository
	reactionsSvc      *reactions.Service
	reactionsH        *handler.ReactionsHandler
	notificationsRepo domain.NotificationsRepository
	notificationsSvc  *notifications.Service
	notificationsH    *handler.NotificationsHandler
	bgPrefsRepo       domain.BackgroundPrefsRepository
	bgH               *handler.BackgroundHandler
	authMgr           *auth.Manager
	csrfMgr           *auth.CSRFManager
	setupSvc          *cms.SetupService
	postSvc           *cms.PostService
	constructSvc      *cms.ConstructService
	mediaSvc          *cms.MediaService
	backupSvc         *cms.BackupService
	tracker           *analytics.Tracker
	collector         *metrics.Collector
	renderer          *handler.TemplateRenderer
	registry          *module.Registry
	adminH            *handler.AdminHandler
	setupH            *handler.SetupHandler
	seoH              *handler.SEOHandler
	cliH              *handler.CLIHandler
	sseH              *handler.SSEHandler

	secAuthRepo        domain.SecurityAuthRepository
	backupRecordRepo   domain.BackupRecordRepository
	totpSvc            *auth.TOTPService
	oauthSvc           *oauth.Service
	backupMgr          *cms.BackupManager
	securityAdmH       *handler.SecurityAdminHandler
	backupAdmH         *handler.BackupAdminHandler
	oauthH             *handler.OAuthHandler
	adminRouteState    atomic.Pointer[AdminRouteState]
	mountAdminPath     string
	adminPathEnvLocked bool
	concealEnvLocked   bool
	ipAllowEnvLocked   bool
}

// New constructs a Server with all services, routes, and security middleware wired.
func New(cfg config.Config, db *sqlite.DB, bus *eventbus.Bus, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	s := &Server{
		cfg:        cfg,
		db:         db,
		bus:        bus,
		logger:     logger,
		mux:        http.NewServeMux(),
		startedAt:  time.Now().UTC(),
		cfPurgeSem: make(chan struct{}, 4),
	}

	renderer, err := handler.NewTemplateRenderer()
	if err != nil {
		logger.Error("failed to parse embedded templates", "error", err)
	}
	s.renderer = renderer

	s.mountAdminPath = config.NormalizeAdminPath(cfg.AdminPath)
	if envPath, ok := os.LookupEnv("SIMPLECMS_ADMIN_PATH"); ok && strings.TrimSpace(envPath) != "" {
		s.adminPathEnvLocked = true
	}
	if envConceal, ok := os.LookupEnv("SIMPLECMS_ADMIN_CONCEAL"); ok && strings.TrimSpace(envConceal) != "" {
		s.concealEnvLocked = true
	}
	if envAllow, ok := os.LookupEnv("SIMPLECMS_ADMIN_IP_ALLOWLIST"); ok && strings.TrimSpace(envAllow) != "" {
		s.ipAllowEnvLocked = true
	}

	activeAdminPath := s.mountAdminPath
	activeConceal := cfg.AdminConceal
	var activeIPAllowlist *security.IPAllowlist

	if db != nil {
		settingsRepo := sqlite.NewSettingsRepo(db)
		userRepo := sqlite.NewUserRepo(db)
		sessionRepo := sqlite.NewSessionRepo(db)
		postRepo := sqlite.NewPostRepo(db)
		constructRepo := sqlite.NewConstructRepo(db)
		mediaRepo := sqlite.NewMediaRepo(db)
		analyticsRepo := sqlite.NewAnalyticsRepo(db)
		s.secAuthRepo = sqlite.NewSecurityAuthRepo(db)
		s.backupRecordRepo = sqlite.NewBackupRecordRepo(db)

		// Resolve runtime admin_path and admin_conceal (env vars win when explicitly set).
		if !s.adminPathEnvLocked {
			if dbPath, err := settingsRepo.Get(context.Background(), "admin_path"); err == nil && strings.TrimSpace(dbPath) != "" {
				if validated, vErr := config.ValidateAdminPath(strings.TrimSpace(dbPath)); vErr == nil {
					activeAdminPath = validated
				}
			}
		}
		if !s.concealEnvLocked {
			if dbConceal, err := settingsRepo.Get(context.Background(), "admin_conceal"); err == nil && strings.TrimSpace(dbConceal) != "" {
				activeConceal = strings.EqualFold(strings.TrimSpace(dbConceal), "true")
			}
		}
		if s.ipAllowEnvLocked {
			al, alErr := security.ParseIPAllowlist(cfg.AdminIPAllowlist)
			if alErr != nil {
				logger.Error("invalid SIMPLECMS_ADMIN_IP_ALLOWLIST", "error", alErr)
			} else {
				activeIPAllowlist = al
			}
		} else {
			enabledStr, _ := settingsRepo.Get(context.Background(), security.SettingAdminIPAllowlistEnabled)
			entriesStr, _ := settingsRepo.Get(context.Background(), security.SettingAdminIPAllowlistCIDRs)
			if strings.TrimSpace(entriesStr) == "" {
				entriesStr, _ = settingsRepo.Get(context.Background(), "admin_ip_allowlist")
			}
			alEnabled := strings.EqualFold(strings.TrimSpace(enabledStr), "true")
			if al, alErr := security.NewIPAllowlist(alEnabled, entriesStr); alErr == nil {
				activeIPAllowlist = al
			} else {
				logger.Error("invalid stored admin IP allowlist", "error", alErr)
			}
		}

		mediaDir := cfg.MediaDir
		if mediaDir == "" {
			mediaDir = filepath.Join(os.TempDir(), "simplecms-media")
		}
		mediaSvc, mErr := cms.NewMediaService(mediaRepo, mediaDir)
		if mErr != nil {
			logger.Error("failed to initialize media directory", "error", mErr)
		} else if mediaSvc != nil && cfg.MaxUploadBytes > 0 {
			mediaSvc.SetMaxUploadBytes(cfg.MaxUploadBytes)
		}

		s.settingsRepo = settingsRepo
		s.userRepo = userRepo
		s.sessionRepo = sessionRepo
		s.analyticsRepo = analyticsRepo
		s.auditRepo = sqlite.NewAuditRepo(db)
		redirectRepo := sqlite.NewRedirectRepo(db)
		s.notFoundRepo = sqlite.NewNotFoundRepo(db)
		s.indexNowRepo = sqlite.NewIndexNowRepo(db)

		vault, vErr := security.NewVault(cfg.Secret)
		if vErr != nil {
			logger.Warn("secret vault disabled", "reason", vErr)
			vault, _ = security.NewVault("")
		}
		s.vault = vault

		siteDomain, _ := settingsRepo.Get(context.Background(), "site_domain")
		s.redirectSvc = seo.NewRedirectService(context.Background(), redirectRepo, fallbackBaseURL(siteDomain, cfg.BaseURL))
		s.indexNowSvc = seo.NewIndexNowService(settingsRepo, s.indexNowRepo, siteDomain)
		s.notFoundTrack = seo.NewNotFoundTracker(s.notFoundRepo)
		s.ogGen = seo.NewOGGenerator()

		cfMode := cfg.CloudflareMode
		if cfMode == cloudflare.ModeOff {
			if dbMode, err := settingsRepo.Get(context.Background(), "cf_mode"); err == nil && dbMode != "" {
				cfMode = dbMode
			}
		}
		cfOriginLock := cfg.CloudflareOriginLock
		if !cfOriginLock {
			if dbLock, err := settingsRepo.Get(context.Background(), "cf_origin_lock"); err == nil && dbLock == "true" {
				cfOriginLock = true
			}
		}
		s.cfMgr = cloudflare.NewManager(cfMode, cfOriginLock, cfg.CloudflareTrustedProxies)
		s.cfMgr.SetOriginAuthSecret(cfg.Secret)
		auth.SetClientIPResolver(s.cfMgr.ClientIP)

		if cfMode != cloudflare.ModeOff {
			if !cfOriginLock {
				logger.Warn("SECURITY WARNING: SIMPLECMS_CF_ORIGIN_LOCK is false while Cloudflare mode is enabled; origin is exposed to direct connections", "cf_mode", cfMode)
			}
			if strings.TrimSpace(cfg.Secret) == "" {
				logger.Warn("SECURITY WARNING: SIMPLECMS_SECRET is empty while Cloudflare mode is enabled; X-Origin-Auth check is fail-closed", "cf_mode", cfMode)
			}
			if cfMode == cloudflare.ModeTunnel {
				addrTrim := strings.TrimSpace(cfg.Addr)
				if strings.HasPrefix(addrTrim, ":") || strings.HasPrefix(addrTrim, "0.0.0.0:") || strings.HasPrefix(addrTrim, "[::]:") {
					logger.Warn("OPSEC WARNING: listening on wildcard address in Cloudflare tunnel mode; binding to 127.0.0.1:8080 or internal network is safer", "addr", cfg.Addr)
				}
			}
		}

		s.turnstileSvc = turnstile.NewService(cfg, settingsRepo, vault, s.auditRepo)
		s.authMgr = auth.NewManager(sessionRepo, userRepo, settingsRepo, cfg.SecureCookies)
		s.csrfMgr = auth.NewCSRFManager(settingsRepo, cfg.SecureCookies)
		s.rbacRepo = sqlite.NewRBACRepo(db)
		s.rbacSvc = rbac.NewService(s.rbacRepo, s.auditRepo, bus, func() bool {
			return s.registry != nil && s.registry.IsEnabled("rbac")
		})
		s.accountsRepo = sqlite.NewAccountsRepo(db)
		s.accountsSvc = accounts.NewService(s.accountsRepo, s.rbacSvc, settingsRepo, vault, s.auditRepo, bus, nil, cfg.SecureCookies, func() bool {
			return s.registry != nil && s.registry.IsEnabled("accounts")
		})
		s.accountsSvc.SetAdminSessionRepo(sessionRepo)
		s.setupSvc = cms.NewSetupService(context.Background(), settingsRepo, userRepo)
		s.setupSvc.SetOnComplete(func(setupCtx context.Context) {
			s.syncRBACPermissions(setupCtx)
		})
		s.postSvc = cms.NewPostService(postRepo, cms.NewMarkdownRenderer())
		s.postSvc.SetSlugChangeHook(func(ctx context.Context, oldSlug, newSlug string) {
			if s.redirectSvc == nil {
				return
			}
			if err := s.redirectSvc.Upsert(ctx, "/datalogs/"+oldSlug, "/datalogs/"+newSlug, http.StatusMovedPermanently); err != nil {
				logger.Warn("auto-301 redirect creation failed", "old_slug", oldSlug, "new_slug", newSlug, "error", err)
			}
		})
		s.constructSvc = cms.NewConstructService(constructRepo, bus)
		s.mediaSvc = mediaSvc
		s.backupSvc = cms.NewBackupService(db, postRepo, mediaRepo, mediaDir)
		backupDir := cfg.BackupDir
		if strings.TrimSpace(backupDir) == "" {
			backupDir = filepath.Join(os.TempDir(), "simplecms-backups")
		}
		bmCfg := cms.BackupManagerConfig{
			BackupDir:   backupDir,
			MediaDir:    mediaDir,
			DBPath:      cfg.DBPath,
			BackupStore: db,
			Records:     s.backupRecordRepo,
			Posts:       postRepo,
			Media:       mediaRepo,
			Settings:    settingsRepo,
			Audit:       s.auditRepo,
		}
		if db.Engine() != database.EngineSQLite && db.Database() != nil {
			bmCfg.DBExporter = database.NewBackupExporter(db.Database(), database.ConfigFromAppConfig(cfg))
		}
		bm, bmErr := cms.NewBackupManager(bmCfg)
		if bmErr != nil {
			logger.Error("failed to initialize backup manager", "error", bmErr)
		}
		s.backupMgr = bm
		siteIssuer, _ := settingsRepo.Get(context.Background(), "site_name")
		s.totpSvc = auth.NewTOTPService(s.secAuthRepo, settingsRepo, vault, s.auditRepo, siteIssuer)
		s.totpSvc.SetSessionRepo(s.sessionRepo)
		s.oauthSvc = oauth.NewService(s.secAuthRepo, vault, s.auditRepo)
		s.moderationRepo = sqlite.NewModerationRepo(db)
		s.moderationSvc = moderation.NewService(
			s.moderationRepo,
			s.postSvc,
			s.constructSvc,
			s.mediaSvc,
			s.accountsRepo,
			s.rbacSvc,
			s.rbacSvc,
			settingsRepo,
			s.auditRepo,
			bus,
			func() bool {
				return s.registry != nil && s.registry.IsEnabled("moderation")
			},
		)
		s.moderationSvc.SetAdminSessionRepo(sessionRepo)
		s.commentsRepo = sqlite.NewCommentsRepo(db)
		s.commentsSvc = comments.NewService(
			s.commentsRepo,
			postRepo,
			constructRepo,
			s.moderationRepo,
			s.rbacSvc,
			settingsRepo,
			s.auditRepo,
			s.turnstileSvc,
			bus,
			func() bool { return s.registry != nil && s.registry.IsEnabled("comments") },
			func() bool { return s.registry != nil && s.registry.IsEnabled("moderation") },
			func() bool { return s.registry != nil && s.registry.IsEnabled("constructs") },
		)
		s.reactionsRepo = sqlite.NewReactionsRepo(db)
		s.reactionsSvc = reactions.NewService(
			s.reactionsRepo,
			postRepo,
			constructRepo,
			s.commentsRepo,
			s.accountsRepo,
			settingsRepo,
			bus,
			func() bool { return s.registry != nil && s.registry.IsEnabled("reactions") },
		)
		s.notificationsRepo = sqlite.NewNotificationsRepo(db)
		s.notificationsSvc = notifications.NewService(
			s.notificationsRepo,
			s.accountsRepo,
			postRepo,
			settingsRepo,
			vault,
			bus,
			s.reactionsSvc.ListSubscribers,
			cfg.BaseURL,
			config.NormalizeAdminPath(cfg.AdminPath),
			func() bool { return s.registry != nil && s.registry.IsEnabled("notifications") },
		)
		s.tracker = analytics.NewTracker(analyticsRepo, settingsRepo, 512)
		s.collector = metrics.NewCollector(db, bus, s.tracker)
	} else {
		s.collector = metrics.NewCollector(nil, bus, nil)
	}

	s.adminRouteState.Store(&AdminRouteState{
		MountPath:   s.mountAdminPath,
		ActivePath:  activeAdminPath,
		Conceal:     activeConceal,
		IPAllowlist: activeIPAllowlist,
	})

	s.registerRoutes()
	s.setupModuleRegistry()
	s.mountPhase11Routes()
	if activeAdminPath != s.mountAdminPath {
		s.UpdateAdminRoute(activeAdminPath, activeConceal)
	}

	var coreHandler http.Handler = s.mux
	var notFoundFn http.HandlerFunc
	if s.publicH != nil {
		notFoundFn = s.publicH.RenderNotFound
	}
	var adminOpts AdminRouteOptions
	if s.accountsSvc != nil {
		adminOpts.UserSessionFn = func(req *http.Request) (*domain.UserSession, *domain.User) {
			sess, u, err := s.accountsSvc.Authenticate(req)
			if err != nil {
				return nil, nil
			}
			return sess, u
		}
	}
	if s.adminH != nil {
		adminOpts.CanAccessAdminPanel = s.adminH.CanAccessAdminPanel
	}
	coreHandler = AdminRouteMiddlewareWithOptions(
		func() AdminRouteState {
			if st := s.adminRouteState.Load(); st != nil {
				return *st
			}
			return AdminRouteState{MountPath: s.mountAdminPath, ActivePath: s.mountAdminPath}
		},
		s.cfMgr,
		s.authMgr,
		s.auditRepo,
		notFoundFn,
		adminOpts,
	)(coreHandler)
	if s.redirectSvc != nil && s.publicH != nil {
		redirMW := s.redirectSvc.Middleware(func(w http.ResponseWriter, r *http.Request) {
			lang := "en"
			if s.settingsRepo != nil {
				siteDef, _ := s.settingsRepo.Get(r.Context(), "site_lang")
				lang = i18n.ResolveLang(r, siteDef)
			}
			s.publicH.RenderErrorStatus(w, r, http.StatusGone, i18n.T(lang, "err.gone_heading"), i18n.T(lang, "err.gone_msg"))
		})
		coreHandler = func(next http.Handler) http.Handler {
			redirected := redirMW(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if s.registry != nil && !s.registry.IsEnabled("seo") {
					next.ServeHTTP(w, r)
					return
				}
				redirected.ServeHTTP(w, r)
			})
		}(coreHandler)
	}
	if s.setupSvc != nil {
		trackMW := AnalyticsMiddleware(s.tracker, s.settingsRepo, s.authMgr)
		coreHandler = func(next http.Handler) http.Handler {
			tracked := trackMW(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if s.registry != nil && !s.registry.IsEnabled("analytics") {
					next.ServeHTTP(w, r)
					return
				}
				tracked.ServeHTTP(w, r)
			})
		}(coreHandler)
		var notFoundFn http.HandlerFunc
		if s.publicH != nil {
			notFoundFn = s.publicH.RenderNotFound
		}
		coreHandler = s.setupSvc.SetupGuardMiddlewareWithNotFound(notFoundFn)(coreHandler)
	}
	if s.authMgr != nil && s.adminH != nil {
		coreHandler = AdminNavMiddleware(s.authMgr, adminOpts, s.ActiveAdminPath)(coreHandler)
	}
	if s.cfMgr != nil {
		coreHandler = s.cfMgr.OriginLockMiddleware(coreHandler)
	}
	if s.settingsRepo != nil {
		coreHandler = XRobotsMiddlewareWithAdminPathFunc(s.settingsRepo, s.ActiveAdminPath)(coreHandler)
	}
	var tsCheck func(*http.Request) bool
	if s.turnstileSvc != nil {
		tsCheck = func(r *http.Request) bool {
			return s.turnstileSvc.IsAnyEnabled(r.Context())
		}
	}
	coreHandler = SecurityHeadersWithTurnstile(tsCheck)(RequestLogger(logger, bus, s.collector)(Recoverer(logger)(coreHandler)))

	s.httpSrv = &http.Server{
		Addr:              cfg.Addr,
		Handler:           coreHandler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      0, // Required for long-lived SSE streams
		IdleTimeout:       60 * time.Second,
	}

	return s
}

// Service accessors for handlers, tests, and lifecycle management.
func (s *Server) Mux() *http.ServeMux                           { return s.mux }
func (s *Server) Handler() http.Handler                         { return s.httpSrv.Handler }
func (s *Server) SetupService() *cms.SetupService               { return s.setupSvc }
func (s *Server) PostService() *cms.PostService                 { return s.postSvc }
func (s *Server) ConstructService() *cms.ConstructService       { return s.constructSvc }
func (s *Server) MediaService() *cms.MediaService               { return s.mediaSvc }
func (s *Server) AuthManager() *auth.Manager                    { return s.authMgr }
func (s *Server) AnalyticsTracker() *analytics.Tracker          { return s.tracker }
func (s *Server) TurnstileService() *turnstile.Service          { return s.turnstileSvc }
func (s *Server) CloudflareManager() *cloudflare.Manager        { return s.cfMgr }
func (s *Server) CloudflareHandler() *handler.CloudflareHandler { return s.cfHandler }
func (s *Server) RedirectService() *seo.RedirectService         { return s.redirectSvc }
func (s *Server) IndexNowService() *seo.IndexNowService         { return s.indexNowSvc }
func (s *Server) Registry() *module.Registry                    { return s.registry }
func (s *Server) RBACService() *rbac.Service                    { return s.rbacSvc }
func (s *Server) AccountsService() *accounts.Service            { return s.accountsSvc }
func (s *Server) ModerationService() *moderation.Service        { return s.moderationSvc }
func (s *Server) CommentsService() *comments.Service            { return s.commentsSvc }
func (s *Server) ReactionsService() *reactions.Service          { return s.reactionsSvc }
func (s *Server) NotificationsService() *notifications.Service  { return s.notificationsSvc }
func (s *Server) TOTPService() *auth.TOTPService                { return s.totpSvc }
func (s *Server) OAuthService() *oauth.Service                  { return s.oauthSvc }
func (s *Server) BackupManager() *cms.BackupManager             { return s.backupMgr }

// ActiveAdminPath returns the currently active runtime admin path prefix.
func (s *Server) ActiveAdminPath() string {
	if st := s.adminRouteState.Load(); st != nil && st.ActivePath != "" {
		return st.ActivePath
	}
	if s.mountAdminPath != "" {
		return s.mountAdminPath
	}
	return config.NormalizeAdminPath(s.cfg.AdminPath)
}

func (s *Server) activeAdminConceal() bool {
	if st := s.adminRouteState.Load(); st != nil {
		return st.Conceal
	}
	return s.cfg.AdminConceal
}

// UpdateAdminRoute atomically updates the active admin_path and admin_conceal state across all handlers.
func (s *Server) UpdateAdminRoute(newPath string, conceal bool) {
	newPath = strings.TrimRight(strings.TrimSpace(newPath), "/")
	if newPath == "" {
		newPath = "/_sysadmin"
	}
	prev := s.adminRouteState.Load()
	next := &AdminRouteState{
		MountPath:  s.mountAdminPath,
		ActivePath: newPath,
		Conceal:    conceal,
	}
	if prev != nil {
		next.IPAllowlist = prev.IPAllowlist
		if next.MountPath == "" {
			next.MountPath = prev.MountPath
		}
	}
	s.adminRouteState.Store(next)

	if s.redirectSvc != nil {
		s.redirectSvc.SetAdminPath(newPath)
	}
	if s.tracker != nil {
		s.tracker.SetAdminPath(newPath)
	}
	if s.seoH != nil {
		s.seoH.SetAdminPath(newPath)
		s.seoH.SetAdminConceal(conceal)
	}
	if s.publicH != nil {
		s.publicH.SetAdminPath(newPath)
	}
	if s.adminH != nil {
		s.adminH.SetAdminPath(newPath)
	}
	if s.rbacAdminH != nil {
		s.rbacAdminH.SetAdminPath(newPath)
	}
	if s.accountsPubH != nil {
		s.accountsPubH.SetAdminPath(newPath)
	}
	if s.accountsAdmH != nil {
		s.accountsAdmH.SetAdminPath(newPath)
	}
	if s.moderationAdmH != nil {
		s.moderationAdmH.SetAdminPath(newPath)
	}
	if s.moderationAuthH != nil {
		s.moderationAuthH.SetAdminPath(newPath)
	}
	if s.commentsH != nil {
		s.commentsH.SetAdminPath(newPath)
	}
	if s.reactionsH != nil {
		s.reactionsH.SetAdminPath(newPath)
	}
	if s.notificationsH != nil {
		s.notificationsH.SetAdminPath(newPath)
	}
	if s.cfHandler != nil {
		s.cfHandler.SetAdminPath(newPath)
	}
	if s.seoAdminH != nil {
		s.seoAdminH.SetAdminPath(newPath)
	}
	if s.securityAdmH != nil {
		s.securityAdmH.SetAdminPath(newPath)
	}
	if s.backupAdmH != nil {
		s.backupAdmH.SetAdminPath(newPath)
	}
	if s.oauthH != nil {
		s.oauthH.SetAdminPath(newPath)
		s.oauthH.SetAdminConceal(conceal)
	}
}

// UpdateIPAllowlist atomically replaces the runtime IPAllowlist enforced on admin routes.
func (s *Server) UpdateIPAllowlist(al *security.IPAllowlist) {
	prev := s.adminRouteState.Load()
	next := &AdminRouteState{
		MountPath:   s.mountAdminPath,
		ActivePath:  s.ActiveAdminPath(),
		IPAllowlist: al,
	}
	if prev != nil {
		next.Conceal = prev.Conceal
		if next.MountPath == "" {
			next.MountPath = prev.MountPath
		}
		if next.ActivePath == "" {
			next.ActivePath = prev.ActivePath
		}
	}
	s.adminRouteState.Store(next)
}

func (s *Server) registerRoutes() {
	if s.db == nil || s.renderer == nil {
		return
	}

	s.setupH = handler.NewSetupHandler(s.renderer, s.setupSvc, s.mediaSvc, s.csrfMgr, s.turnstileSvc)
	s.setupH.SetDefaultDBPath(s.cfg.DBPath)
	s.setupH.SetOnComplete(func(setupCtx context.Context, input cms.SetupInput) {
		nextPath := s.ActiveAdminPath()
		if !s.adminPathEnvLocked && strings.TrimSpace(input.AdminPath) != "" {
			if validated, err := config.ValidateAdminPath(input.AdminPath); err == nil {
				nextPath = validated
			}
		}
		nextConceal := s.cfg.AdminConceal
		if !s.concealEnvLocked {
			nextConceal = input.AdminConceal
		}
		s.UpdateAdminRoute(nextPath, nextConceal)
		s.syncRBACPermissions(setupCtx)
	})

	adminPath := s.ActiveAdminPath()
	s.redirectSvc.SetAdminPath(adminPath)
	s.tracker.SetAdminPath(adminPath)

	s.seoH = handler.NewSEOHandler(s.cfg, s.settingsRepo, s.postSvc)
	s.seoH.SetExtras(s.constructSvc, s.mediaSvc)
	s.seoH.SetAdminPath(adminPath)
	s.seoH.SetAdminConceal(s.activeAdminConceal())

	publicH := handler.NewPublicHandler(s.renderer, s.settingsRepo, s.postSvc, s.constructSvc, s.mediaSvc, s.collector, s.turnstileSvc)
	publicH.SetSEO(s.ogGen, s.notFoundTrack, s.seoH)
	publicH.SetAdminPath(adminPath)
	if s.accountsSvc != nil {
		publicH.SetCurrentUserResolver(func(req *http.Request) *domain.User {
			_, u, err := s.accountsSvc.Authenticate(req)
			if err != nil {
				return nil
			}
			return u
		})
		publicH.SetUserSessionResolver(func(req *http.Request) (*domain.UserSession, *domain.User) {
			sess, u, err := s.accountsSvc.Authenticate(req)
			if err != nil {
				return nil, nil
			}
			return sess, u
		})
	}
	publicH.SetModerationAuth(s.authMgr, s.rbacSvc)
	s.publicH = publicH

	if s.renderer != nil {
		s.renderer.SetAuthorizer(s.rbacSvc)
		s.renderer.SetAdminConcealChecker(s.activeAdminConceal)
		if s.moderationSvc != nil {
			s.renderer.SetModerationPendingCounter(s.moderationSvc.CountPending)
		}
		if s.notificationsSvc != nil {
			s.renderer.SetUnreadNotifCounter(s.notificationsSvc.CountUnread)
		}
	}

	s.cliH = handler.NewCLIHandler(s.settingsRepo, s.postSvc, s.constructSvc, s.collector)
	s.sseH = handler.NewSSEHandler(s.settingsRepo, s.bus, s.collector)

	// Admin Control Center (configurable SIMPLECMS_ADMIN_PATH)
	adminH := handler.NewAdminHandler(
		s.renderer,
		s.settingsRepo,
		s.userRepo,
		s.authMgr,
		s.csrfMgr,
		s.postSvc,
		s.constructSvc,
		s.mediaSvc,
		s.backupSvc,
		s.analyticsRepo,
		s.tracker,
		s.collector,
		s.bus,
		s.turnstileSvc,
	)
	adminH.SetAdminPath(adminPath)
	adminH.SetMountPath(s.mountAdminPath)
	adminH.SetAuthorizer(s.rbacSvc)
	adminH.SetAuditRepo(s.auditRepo)
	adminH.SetBaseURL(s.cfg.BaseURL)
	adminH.SetTOTPService(s.totpSvc, s.cfg.SecureCookies)
	adminH.SetOAuthService(s.oauthSvc)
	if s.accountsSvc != nil {
		adminH.SetUserSessionResolver(func(req *http.Request) (*domain.UserSession, *domain.User) {
			sess, u, err := s.accountsSvc.Authenticate(req)
			if err != nil {
				return nil, nil
			}
			return sess, u
		})
	}
	adminH.SetOnSync(s.syncRBACPermissions)
	s.adminH = adminH

	adminSessFn := func(req *http.Request) (*domain.Session, *domain.User) {
		if s.authMgr == nil || !s.authMgr.HasSessionCookie(req) {
			return nil, nil
		}
		sess, u, err := s.authMgr.Authenticate(req)
		if err != nil {
			return nil, nil
		}
		return sess, u
	}
	adminPanelFn := s.adminH.CanAccessAdminPanel
	if s.publicH != nil {
		s.publicH.SetAdminSessionResolver(adminSessFn)
		s.publicH.SetAdminPanelChecker(adminPanelFn)
	}

	s.securityAdmH = handler.NewSecurityAdminHandler(
		s.renderer,
		s.settingsRepo,
		s.secAuthRepo,
		s.sessionRepo,
		s.auditRepo,
		s.vault,
		s.totpSvc,
		s.oauthSvc,
		handler.SecurityAdminConfig{
			AdminPathEnvLocked:    s.adminPathEnvLocked,
			AdminConcealEnvLocked: s.concealEnvLocked,
			IPAllowlistEnvLocked:  s.ipAllowEnvLocked,
			BaseURL:               s.cfg.BaseURL,
			ClientIPFn:            s.cfMgr.ClientIP,
			OnAdminRouteChange:    s.UpdateAdminRoute,
			OnIPAllowlistChange:   s.UpdateIPAllowlist,
		},
	)
	s.securityAdmH.SetAdminPath(adminPath)

	s.backupAdmH = handler.NewBackupAdminHandler(
		s.renderer,
		s.settingsRepo,
		s.backupMgr,
		s.auditRepo,
		s.cfg.BackupDir,
	)
	s.backupAdmH.SetAdminPath(adminPath)

	s.oauthH = handler.NewOAuthHandler(
		s.oauthSvc,
		s.authMgr,
		s.userRepo,
		s.settingsRepo,
		s.adminH,
		s.cfg.BaseURL,
		s.cfg.SecureCookies,
	)
	s.oauthH.SetAdminPath(adminPath)
	s.oauthH.SetAdminConceal(s.activeAdminConceal())
	s.oauthH.SetAccessControl(func() *security.IPAllowlist {
		if st := s.adminRouteState.Load(); st != nil {
			return st.IPAllowlist
		}
		return nil
	}, s.cfMgr.ClientIP)
	if s.securityAdmH != nil {
		s.securityAdmH.SetOAuthHandler(s.oauthH)
	}

	s.rbacAdminH = handler.NewRBACAdminHandler(s.renderer, s.settingsRepo, s.rbacSvc)
	s.rbacAdminH.SetAdminPath(adminPath)

	s.accountsPubH = handler.NewAccountsPublicHandler(s.renderer, s.settingsRepo, s.accountsSvc, s.rbacSvc, s.mediaSvc, s.csrfMgr, s.turnstileSvc)
	s.accountsPubH.SetAdminSessionEnd(s.adminH.EndSession)
	s.accountsPubH.SetAdminPath(adminPath)
	s.accountsPubH.SetNotFound(publicH.RenderNotFound)

	s.accountsAdmH = handler.NewAccountsAdminHandler(s.renderer, s.settingsRepo, s.accountsSvc, s.rbacSvc, s.vault)
	s.accountsAdmH.SetAdminPath(adminPath)

	if s.moderationSvc != nil {
		s.moderationSvc.SetOnPublish(func(ctx context.Context, post *domain.Post) {
			if post == nil || post.NoIndex {
				return
			}
			all, _ := s.settingsRepo.GetAll(ctx)
			base := strings.TrimRight(strings.TrimSpace(all["site_domain"]), "/")
			if base == "" {
				base = strings.TrimRight(strings.TrimSpace(s.cfg.BaseURL), "/")
			}
			if base == "" {
				return
			}
			postURL := base + "/datalogs/" + post.Slug
			if s.indexNowSvc != nil {
				s.indexNowSvc.Enqueue(postURL)
			}
			if s.cfHandler != nil && s.cfHandler.IsTokenConnected(ctx) && (s.registry == nil || s.registry.IsEnabled("cloudflare")) {
				s.enqueueCFPurge(ctx, []string{postURL, base + "/", base + "/datalogs", base + "/sitemap.xml", base + "/rss.xml", base + "/atom.xml"})
			}
		})
		s.moderationAdmH = handler.NewModerationAdminHandler(s.renderer, s.settingsRepo, s.moderationSvc)
		s.moderationAdmH.SetAdminPath(adminPath)
		s.moderationAuthH = handler.NewModerationAuthorHandler(s.renderer, s.settingsRepo, s.moderationSvc, s.postSvc, s.constructSvc, s.mediaSvc, s.rbacSvc)
		s.moderationAuthH.SetAdminPath(adminPath)
		s.moderationAuthH.SetNotFound(publicH.RenderNotFound)
	}
	if s.commentsSvc != nil {
		s.commentsH = handler.NewCommentsHandler(s.renderer, s.settingsRepo, s.commentsSvc, s.csrfMgr, s.turnstileSvc, s.rbacSvc, s.bus)
		s.commentsH.SetAdminPath(adminPath)
		if s.accountsSvc != nil {
			s.commentsH.SetUserSessionResolver(func(req *http.Request) (*domain.UserSession, *domain.User) {
				sess, u, err := s.accountsSvc.Authenticate(req)
				if err != nil {
					return nil, nil
				}
				return sess, u
			})
		}
		s.commentsH.SetAdminSessionResolver(adminSessFn)
		s.commentsH.SetAdminPanelChecker(adminPanelFn)
	}
	if s.reactionsSvc != nil {
		s.reactionsH = handler.NewReactionsHandler(s.renderer, s.settingsRepo, s.reactionsSvc)
		s.reactionsH.SetAdminPath(adminPath)
	}
	if s.notificationsSvc != nil {
		s.notificationsH = handler.NewNotificationsHandler(s.renderer, s.settingsRepo, s.notificationsSvc, s.bus)
		s.notificationsH.SetAdminPath(adminPath)
	}
	if s.db != nil {
		s.bgPrefsRepo = sqlite.NewBackgroundRepo(s.db)
		s.bgH = handler.NewBackgroundHandler(s.renderer, s.bgPrefsRepo, s.settingsRepo)
		s.bgH.SetEventBus(s.bus)
		if s.accountsSvc != nil {
			s.bgH.SetUserAuthenticator(func(req *http.Request) (*domain.UserSession, *domain.User) {
				sess, u, err := s.accountsSvc.Authenticate(req)
				if err != nil {
					return nil, nil
				}
				return sess, u
			})
		}
		publicH.SetBackgroundPrefs(s.bgPrefsRepo)
		s.accountsPubH.SetBackgroundPrefs(s.bgPrefsRepo)
	}

	// Cloudflare & Turnstile Control Center
	s.cfHandler = handler.NewCloudflareHandler(
		s.cfg,
		s.renderer,
		s.settingsRepo,
		s.userRepo,
		s.auditRepo,
		s.vault,
		s.cfMgr,
		s.turnstileSvc,
	)
	s.cfHandler.SetAdminPath(adminPath)
	s.cfHandler.SetAuthorizer(s.rbacSvc)

	// SEO Control Center
	adminH.SetSEO(s.indexNowSvc, func(ctx context.Context, urls []string) {
		if s.registry != nil && !s.registry.IsEnabled("cloudflare") {
			return
		}
		if s.cfHandler == nil || !s.cfHandler.IsTokenConnected(ctx) {
			return
		}
		s.enqueueCFPurge(ctx, append([]string(nil), urls...))
	})

	s.seoAdminH = handler.NewSEOAdminHandler(
		s.renderer,
		s.settingsRepo,
		s.postSvc,
		s.constructSvc,
		s.mediaSvc,
		s.auditRepo,
		s.redirectSvc,
		s.notFoundRepo,
		s.indexNowSvc,
		s.indexNowRepo,
		s.seoH,
		s.cfHandler,
	)
	s.seoAdminH.SetAdminPath(adminPath)
}

func (s *Server) mountPhase11Routes() {
	if s.db == nil || s.renderer == nil || s.adminH == nil {
		return
	}
	if s.registry != nil {
		if s.securityAdmH != nil {
			s.securityAdmH.SetModuleChecker(s.registry.IsEnabled)
		}
		if s.backupAdmH != nil {
			s.backupAdmH.SetModuleChecker(s.registry.IsEnabled)
		}
	}

	if s.oauthH != nil {
		oauthLimiter := auth.NewRateLimiter(1.0, 15)
		s.mux.Handle("GET /auth/{provider}/login", oauthLimiter.Middleware(http.HandlerFunc(s.oauthH.HandleLogin)))
		s.mux.Handle("GET /auth/{provider}/callback", oauthLimiter.Middleware(http.HandlerFunc(s.oauthH.HandleCallback)))
	}

	mp := s.mountAdminPath
	adm := s.adminH

	if secH := s.securityAdmH; secH != nil {
		secLimiter := auth.NewRateLimiter(1.0, 15)
		guard := func(h http.HandlerFunc) http.Handler {
			return adm.RequireAuth(adm.RequirePermission("core.admin", h))
		}
		guardMut := func(h http.HandlerFunc) http.Handler {
			return secLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("core.admin", h))))
		}
		s.mux.Handle("GET "+mp+"/security", guard(secH.HandlePage))
		s.mux.Handle("POST "+mp+"/security/admin-path", guardMut(secH.HandleAdminPathSave))
		s.mux.Handle("POST "+mp+"/security/ip-allowlist", guardMut(secH.HandleIPAllowlistSave))
		s.mux.Handle("POST "+mp+"/security/2fa/begin", guardMut(secH.Handle2FABegin))
		s.mux.Handle("POST "+mp+"/security/2fa/confirm", guardMut(secH.Handle2FAConfirm))
		s.mux.Handle("POST "+mp+"/security/2fa/recovery-regen", guardMut(secH.Handle2FARegenRecovery))
		s.mux.Handle("POST "+mp+"/security/2fa/disable", guardMut(secH.Handle2FADisable))
		s.mux.Handle("POST "+mp+"/security/2fa/policy", guardMut(secH.Handle2FAPolicy))
		s.mux.Handle("POST "+mp+"/security/oauth/save", guardMut(secH.HandleOAuthSave))
		s.mux.Handle("POST "+mp+"/security/oauth/test", guardMut(secH.HandleOAuthTest))
		s.mux.Handle("POST "+mp+"/security/oauth/unlink", guardMut(secH.HandleOAuthUnlink))
		s.mux.Handle("POST "+mp+"/security/oauth/link/{provider}", guardMut(secH.HandleOAuthLinkStart))
	}

	if bakH := s.backupAdmH; bakH != nil {
		bakLimiter := auth.NewRateLimiter(0.5, 10)
		guard := func(h http.HandlerFunc) http.Handler {
			return adm.RequireAuth(adm.RequirePermission("core.backup", h))
		}
		guardMut := func(h http.HandlerFunc) http.Handler {
			return bakLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("core.backup", h))))
		}
		s.mux.Handle("GET "+mp+"/backups", guard(bakH.HandlePage))
		s.mux.Handle("POST "+mp+"/backups/create", guardMut(bakH.HandleCreate))
		s.mux.Handle("GET "+mp+"/backups/{id}/download", guard(bakH.HandleDownload))
		s.mux.Handle("POST "+mp+"/backups/{id}/delete", guardMut(bakH.HandleDelete))
		s.mux.Handle("POST "+mp+"/backups/{id}/restore", guardMut(bakH.HandleRestore))
		s.mux.Handle("POST "+mp+"/backups/settings", guardMut(bakH.HandleSettingsSave))
	}
}

// StartBackgroundWorkers launches headless setup (if configured), analytics batching,
// telemetry SSE publisher, scheduled post publisher, and construct healthchecks.
func (s *Server) StartBackgroundWorkers(ctx context.Context) error {
	if s.setupSvc != nil {
		if err := s.setupSvc.RunHeadlessAutoSetup(ctx, s.cfg); err != nil {
			return err
		}
		if s.cfg.AutoSetup && s.registry != nil && s.cfg.Preset != "" {
			if _, gErr := s.settingsRepo.Get(ctx, "active_preset"); gErr != nil {
				_ = s.registry.ApplyPreset(ctx, s.cfg.Preset)
				s.syncRBACPermissions(ctx)
			}
		}
	}
	s.workerMu.Lock()
	if s.workerStop != nil {
		s.workerMu.Unlock()
		return nil
	}
	// Decouple workerCtx from SIGTERM so workers finish draining HTTP requests before stopping.
	workerCtx, workerCancel := context.WithCancel(context.WithoutCancel(ctx))
	s.workerStop = workerCancel
	s.shuttingDown = false
	s.workerMu.Unlock()

	if s.collector != nil {
		s.workerMu.Lock()
		if !s.shuttingDown {
			s.bgWG.Add(1)
			go func() {
				defer s.bgWG.Done()
				s.collector.RunPublisher(workerCtx, 5*time.Second)
			}()
		}
		s.workerMu.Unlock()
	}
	if s.backupMgr != nil {
		s.workerMu.Lock()
		if !s.shuttingDown {
			s.bgWG.Add(1)
			go func() {
				defer s.bgWG.Done()
				_ = s.backupMgr.RunScheduler(workerCtx)
			}()
		}
		s.workerMu.Unlock()
	}
	if s.secAuthRepo != nil {
		s.workerMu.Lock()
		if !s.shuttingDown {
			s.bgWG.Add(1)
			go func() {
				defer s.bgWG.Done()
				ticker := time.NewTicker(5 * time.Minute)
				defer ticker.Stop()
				for {
					select {
					case <-workerCtx.Done():
						return
					case <-ticker.C:
						now := time.Now().UTC()
						_, _ = s.secAuthRepo.DeleteExpiredAuthChallenges(workerCtx, now)
						_, _ = s.secAuthRepo.DeleteExpiredOAuthStates(workerCtx, now)
					}
				}
			}()
		}
		s.workerMu.Unlock()
	}
	if s.registry != nil {
		if err := s.registry.StartJobs(workerCtx); err != nil {
			s.StopBackgroundWorkers()
			return err
		}
	}
	return nil
}

// StopBackgroundWorkers cancels background workers and waits for all tracked goroutines to exit.
func (s *Server) StopBackgroundWorkers() {
	s.workerMu.Lock()
	s.shuttingDown = true
	stop := s.workerStop
	s.workerStop = nil
	s.workerMu.Unlock()
	if stop != nil {
		stop()
	}
	if s.registry != nil {
		s.registry.StopJobs()
	}
	s.bgWG.Wait()
}

func fallbackBaseURL(siteDomain, cfgBase string) string {
	d := strings.TrimRight(strings.TrimSpace(siteDomain), "/")
	if d != "" {
		return d
	}
	return strings.TrimRight(strings.TrimSpace(cfgBase), "/")
}

func (s *Server) enqueueCFPurge(ctx context.Context, targets []string) {
	if s.cfHandler == nil || len(targets) == 0 {
		return
	}
	select {
	case s.cfPurgeSem <- struct{}{}:
	default:
		s.logger.Debug("cloudflare auto cache purge skipped: concurrency limit reached")
		return
	}
	s.workerMu.Lock()
	if s.shuttingDown {
		s.workerMu.Unlock()
		<-s.cfPurgeSem
		return
	}
	s.bgWG.Add(1)
	s.workerMu.Unlock()

	baseCtx := context.WithoutCancel(ctx)
	go func(targetURLs []string) {
		defer s.bgWG.Done()
		defer func() { <-s.cfPurgeSem }()
		pCtx, cancel := context.WithTimeout(baseCtx, 5*time.Second)
		defer cancel()
		if err := s.cfHandler.PurgeURLs(pCtx, targetURLs); err != nil {
			s.logger.Debug("cloudflare auto cache purge skipped/failed", "error", err)
		}
	}(targets)
}

type healthResponse struct {
	Status string `json:"status"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	code := http.StatusOK
	status := "ok"

	if s.db != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.db.Ping(ctx); err != nil {
			status = "degraded"
			code = http.StatusServiceUnavailable
		}
	}

	resp := healthResponse{
		Status: status,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(resp)
}

// Run starts the HTTP server and blocks until ctx is cancelled, then performs graceful shutdown.
func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("http server listening", "addr", s.cfg.Addr)
		if err := s.httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	var runErr error
	select {
	case err := <-errCh:
		runErr = err
	case <-ctx.Done():
		s.logger.Info("shutting down http server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.httpSrv.Shutdown(shutdownCtx); err != nil {
			runErr = err
		}
		if err := <-errCh; err != nil && runErr == nil {
			runErr = err
		}
	}
	// Drain background workers only after HTTP handlers stop accepting/serving requests.
	s.StopBackgroundWorkers()
	return runErr
}
