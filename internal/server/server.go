package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/internal/turnstile"
	"github.com/simplecms/simplecms/web"
)

// Version identifies the running SimpleCMS build.
const Version = "0.1.0"

// Server encapsulates the HTTP router, CMS services, middleware chain, and lifecycle management.
type Server struct {
	cfg       config.Config
	db        *sqlite.DB
	bus       *eventbus.Bus
	logger    *slog.Logger
	mux       *http.ServeMux
	httpSrv   *http.Server
	startedAt time.Time

	settingsRepo  domain.SettingsRepository
	userRepo      domain.UserRepository
	sessionRepo   domain.SessionRepository
	analyticsRepo domain.AnalyticsRepository
	auditRepo     domain.AuditRepository
	notFoundRepo  domain.NotFoundRepository
	indexNowRepo  domain.IndexNowRepository
	vault         *security.Vault
	cfMgr         *cloudflare.Manager
	turnstileSvc  *turnstile.Service
	cfHandler     *handler.CloudflareHandler
	redirectSvc   *seo.RedirectService
	indexNowSvc   *seo.IndexNowService
	notFoundTrack *seo.NotFoundTracker
	ogGen         *seo.OGGenerator
	seoAdminH     *handler.SEOAdminHandler
	publicH       *handler.PublicHandler
	authMgr       *auth.Manager
	csrfMgr       *auth.CSRFManager
	setupSvc      *cms.SetupService
	postSvc       *cms.PostService
	constructSvc  *cms.ConstructService
	mediaSvc      *cms.MediaService
	backupSvc     *cms.BackupService
	tracker       *analytics.Tracker
	collector     *metrics.Collector
	renderer      *handler.TemplateRenderer
}

// New constructs a Server with all services, routes, and security middleware wired.
func New(cfg config.Config, db *sqlite.DB, bus *eventbus.Bus, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	s := &Server{
		cfg:       cfg,
		db:        db,
		bus:       bus,
		logger:    logger,
		mux:       http.NewServeMux(),
		startedAt: time.Now().UTC(),
	}

	renderer, err := handler.NewTemplateRenderer()
	if err != nil {
		logger.Error("failed to parse embedded templates", "error", err)
	}
	s.renderer = renderer

	if db != nil {
		settingsRepo := sqlite.NewSettingsRepo(db)
		userRepo := sqlite.NewUserRepo(db)
		sessionRepo := sqlite.NewSessionRepo(db)
		postRepo := sqlite.NewPostRepo(db)
		constructRepo := sqlite.NewConstructRepo(db)
		mediaRepo := sqlite.NewMediaRepo(db)
		analyticsRepo := sqlite.NewAnalyticsRepo(db)

		mediaDir := cfg.MediaDir
		if mediaDir == "" {
			mediaDir = filepath.Join(os.TempDir(), "simplecms-media")
		}
		mediaSvc, mErr := cms.NewMediaService(mediaRepo, mediaDir)
		if mErr != nil {
			logger.Error("failed to initialize media directory", "error", mErr)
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
		s.redirectSvc = seo.NewRedirectService(context.Background(), redirectRepo, siteDomain)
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
		s.setupSvc = cms.NewSetupService(context.Background(), settingsRepo, userRepo)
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
		s.tracker = analytics.NewTracker(analyticsRepo, settingsRepo, 512)
		s.collector = metrics.NewCollector(db, bus, s.tracker)
	} else {
		s.collector = metrics.NewCollector(nil, bus, nil)
	}

	s.registerRoutes()

	var coreHandler http.Handler = s.mux
	if s.redirectSvc != nil && s.publicH != nil {
		coreHandler = s.redirectSvc.Middleware(func(w http.ResponseWriter, r *http.Request) {
			lang := "en"
			if s.settingsRepo != nil {
				siteDef, _ := s.settingsRepo.Get(r.Context(), "site_lang")
				lang = i18n.ResolveLang(r, siteDef)
			}
			s.publicH.RenderErrorStatus(w, r, http.StatusGone, i18n.T(lang, "err.gone_heading"), i18n.T(lang, "err.gone_msg"))
		})(coreHandler)
	}
	if s.setupSvc != nil {
		coreHandler = AnalyticsMiddleware(s.tracker, s.settingsRepo, s.authMgr)(coreHandler)
		var notFoundFn http.HandlerFunc
		if s.publicH != nil {
			notFoundFn = s.publicH.RenderNotFound
		}
		coreHandler = s.setupSvc.SetupGuardMiddlewareWithNotFound(notFoundFn)(coreHandler)
	}
	if s.cfMgr != nil {
		coreHandler = s.cfMgr.OriginLockMiddleware(coreHandler)
	}
	if s.settingsRepo != nil {
		coreHandler = XRobotsMiddlewareWithAdminPath(s.settingsRepo, config.NormalizeAdminPath(s.cfg.AdminPath))(coreHandler)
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
func (s *Server) Mux() *http.ServeMux                 { return s.mux }
func (s *Server) Handler() http.Handler               { return s.httpSrv.Handler }
func (s *Server) SetupService() *cms.SetupService     { return s.setupSvc }
func (s *Server) PostService() *cms.PostService       { return s.postSvc }
func (s *Server) ConstructService() *cms.ConstructService { return s.constructSvc }
func (s *Server) MediaService() *cms.MediaService     { return s.mediaSvc }
func (s *Server) AuthManager() *auth.Manager             { return s.authMgr }
func (s *Server) AnalyticsTracker() *analytics.Tracker    { return s.tracker }
func (s *Server) TurnstileService() *turnstile.Service    { return s.turnstileSvc }
func (s *Server) CloudflareManager() *cloudflare.Manager  { return s.cfMgr }
func (s *Server) CloudflareHandler() *handler.CloudflareHandler { return s.cfHandler }
func (s *Server) RedirectService() *seo.RedirectService        { return s.redirectSvc }
func (s *Server) IndexNowService() *seo.IndexNowService        { return s.indexNowSvc }

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.Handle("GET /metrics", s.collector.PrometheusHandler(s.cfg.MetricsToken))

	if staticSub, err := fs.Sub(web.FS, "static"); err == nil {
		s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(staticSub)))
	}

	if s.db == nil || s.renderer == nil {
		return
	}

	setupLimiter := auth.NewRateLimiter(1.0, 10)
	cliLimiter := auth.NewRateLimiter(4.0, 20)

	setupH := handler.NewSetupHandler(s.renderer, s.setupSvc, s.mediaSvc, s.csrfMgr, s.turnstileSvc)
	s.mux.HandleFunc("GET /setup", setupH.HandleGet)
	s.mux.Handle("POST /setup", setupLimiter.Middleware(s.turnstileSvc.RequireTurnstile("setup", http.HandlerFunc(setupH.HandlePost))))

	adminPath := config.NormalizeAdminPath(s.cfg.AdminPath)
	s.redirectSvc.SetAdminPath(adminPath)
	s.tracker.SetAdminPath(adminPath)

	seoH := handler.NewSEOHandler(s.cfg, s.settingsRepo, s.postSvc)
	seoH.SetExtras(s.constructSvc, s.mediaSvc)
	seoH.SetAdminPath(adminPath)
	s.mux.HandleFunc("GET /rss.xml", seoH.HandleRSS)
	s.mux.HandleFunc("GET /atom.xml", seoH.HandleAtom)
	s.mux.HandleFunc("GET /sitemap.xml", seoH.HandleSitemap)
	s.mux.HandleFunc("GET /robots.txt", seoH.HandleRobots)
	s.mux.HandleFunc("GET /.well-known/security.txt", seoH.HandleSecurityTxt)
	s.mux.HandleFunc("GET /llms.txt", seoH.HandleLLMsTxt)

	publicH := handler.NewPublicHandler(s.renderer, s.settingsRepo, s.postSvc, s.constructSvc, s.mediaSvc, s.collector, s.turnstileSvc)
	publicH.SetSEO(s.ogGen, s.notFoundTrack, seoH)
	publicH.SetAdminPath(adminPath)
	s.publicH = publicH
	s.mux.HandleFunc("GET /", publicH.HandleHome)
	s.mux.HandleFunc("GET /datalogs", publicH.HandleDatalogs)
	s.mux.HandleFunc("GET /datalogs/{slug}", publicH.HandleDatalogDetail)
	s.mux.HandleFunc("GET /constructs", publicH.HandleConstructs)
	s.mux.HandleFunc("GET /lang/{code}", publicH.HandleLangSwitch)
	s.mux.HandleFunc("POST /lang/{code}", publicH.HandleLangSwitch)
	for _, opt := range i18n.SupportedLanguages {
		prefix := "/" + opt.Code
		s.mux.HandleFunc("GET "+prefix, publicH.HandleHome)
		s.mux.HandleFunc("GET "+prefix+"/", publicH.HandleHome)
		s.mux.HandleFunc("GET "+prefix+"/datalogs", publicH.HandleDatalogs)
		s.mux.HandleFunc("GET "+prefix+"/datalogs/{slug}", publicH.HandleDatalogDetail)
		s.mux.HandleFunc("GET "+prefix+"/constructs", publicH.HandleConstructs)
	}
	s.mux.HandleFunc("GET /media/{filename}", publicH.HandleMedia)
	s.mux.HandleFunc("GET /og/{slug}", publicH.HandleOGImage)
	s.mux.HandleFunc("GET /favicon.ico", publicH.HandleFavicon)

	cliH := handler.NewCLIHandler(s.settingsRepo, s.postSvc, s.constructSvc, s.collector)
	s.mux.Handle("POST /api/cli", cliLimiter.Middleware(s.turnstileSvc.RequireTurnstile("cli", http.HandlerFunc(cliH.Handle))))

	sseH := handler.NewSSEHandler(s.settingsRepo, s.bus, s.collector)
	s.mux.HandleFunc("GET /api/sse/metrics", sseH.HandlePublicMetrics)

	// Admin Control Center (configurable SIMPLECMS_ADMIN_PATH)
	loginLimiter := auth.NewRateLimiter(0.5, 8)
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

	s.mux.HandleFunc("GET "+adminPath+"/login", adminH.HandleLoginGet)
	s.mux.Handle("POST "+adminPath+"/login", loginLimiter.Middleware(s.turnstileSvc.RequireTurnstile("login", http.HandlerFunc(adminH.HandleLoginPost))))
	s.mux.Handle("POST "+adminPath+"/logout", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandleLogout))))

	s.mux.Handle("GET "+adminPath, adminH.RequireAuth(http.HandlerFunc(adminH.HandleDashboard)))
	s.mux.Handle("GET "+adminPath+"/posts", adminH.RequireAuth(http.HandlerFunc(adminH.HandlePosts)))
	s.mux.Handle("POST "+adminPath+"/posts/save", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandlePostSave))))
	s.mux.Handle("POST "+adminPath+"/posts/{id}/delete", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandlePostDelete))))

	s.mux.Handle("GET "+adminPath+"/constructs", adminH.RequireAuth(http.HandlerFunc(adminH.HandleConstructs)))
	s.mux.Handle("POST "+adminPath+"/constructs/save", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandleConstructSave))))
	s.mux.Handle("POST "+adminPath+"/constructs/{id}/probe", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandleConstructProbe))))
	s.mux.Handle("POST "+adminPath+"/constructs/{id}/delete", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandleConstructDelete))))

	s.mux.Handle("GET "+adminPath+"/media", adminH.RequireAuth(http.HandlerFunc(adminH.HandleMedia)))
	s.mux.Handle("POST "+adminPath+"/media/upload", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandleMediaUpload))))
	s.mux.Handle("POST "+adminPath+"/media/{id}/delete", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandleMediaDelete))))

	s.mux.Handle("GET "+adminPath+"/settings", adminH.RequireAuth(http.HandlerFunc(adminH.HandleSettingsGet)))
	s.mux.Handle("POST "+adminPath+"/settings", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(adminH.HandleSettingsPost))))

	s.mux.Handle("GET "+adminPath+"/backup.zip", adminH.RequireAuth(http.HandlerFunc(adminH.HandleBackupZip)))
	s.mux.Handle("GET "+adminPath+"/export-md.zip", adminH.RequireAuth(http.HandlerFunc(adminH.HandleExportMarkdownZip)))
	s.mux.Handle("GET "+adminPath+"/sse/logs", adminH.RequireAuth(http.HandlerFunc(adminH.HandleSSELogs)))

	// Cloudflare & Turnstile Control Center
	cfLimiter := auth.NewRateLimiter(2.0, 15)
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
	s.mux.Handle("GET "+adminPath+"/cloudflare", adminH.RequireAuth(http.HandlerFunc(s.cfHandler.HandlePage)))
	s.mux.Handle("POST "+adminPath+"/cloudflare/network", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandleNetworkUpdate)))))
	s.mux.Handle("POST "+adminPath+"/cloudflare/refresh-ranges", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandleRefreshRanges)))))
	s.mux.Handle("POST "+adminPath+"/cloudflare/connect", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandleTokenConnect)))))
	s.mux.Handle("POST "+adminPath+"/cloudflare/verify", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandleTokenVerify)))))
	s.mux.Handle("POST "+adminPath+"/cloudflare/disconnect", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandleTokenDisconnect)))))
	s.mux.Handle("POST "+adminPath+"/cloudflare/turnstile", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandleTurnstileSave)))))
	s.mux.Handle("POST "+adminPath+"/cloudflare/plan", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandlePlan)))))
	s.mux.Handle("POST "+adminPath+"/cloudflare/apply", cfLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.cfHandler.HandleApply)))))

	// SEO Control Center
	adminH.SetSEO(s.indexNowSvc, func(ctx context.Context, urls []string) {
		if s.cfHandler == nil || !s.cfHandler.IsTokenConnected(ctx) {
			return
		}
		baseCtx := context.WithoutCancel(ctx)
		go func(targetURLs []string) {
			pCtx, cancel := context.WithTimeout(baseCtx, 5*time.Second)
			defer cancel()
			if err := s.cfHandler.PurgeURLs(pCtx, targetURLs); err != nil {
				s.logger.Debug("cloudflare auto cache purge skipped/failed", "error", err)
			}
		}(append([]string(nil), urls...))
	})

	seoLimiter := auth.NewRateLimiter(2.0, 20)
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
		seoH,
		s.cfHandler,
	)
	s.seoAdminH.SetAdminPath(adminPath)
	s.mux.Handle("GET "+adminPath+"/seo", adminH.RequireAuth(http.HandlerFunc(s.seoAdminH.HandlePage)))
	s.mux.Handle("POST "+adminPath+"/seo/settings", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleSettingsSave)))))
	s.mux.Handle("POST "+adminPath+"/seo/verify", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleVerifySave)))))
	s.mux.Handle("POST "+adminPath+"/seo/redirects/save", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleRedirectSave)))))
	s.mux.Handle("POST "+adminPath+"/seo/redirects/{id}/delete", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleRedirectDelete)))))
	s.mux.Handle("GET "+adminPath+"/seo/redirects/export", adminH.RequireAuth(http.HandlerFunc(s.seoAdminH.HandleRedirectsExport)))
	s.mux.Handle("POST "+adminPath+"/seo/redirects/import", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleRedirectsImport)))))
	s.mux.Handle("POST "+adminPath+"/seo/404/dismiss", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleNotFoundDismiss)))))
	s.mux.Handle("POST "+adminPath+"/seo/404/clear", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleNotFoundClear)))))
	s.mux.Handle("POST "+adminPath+"/seo/indexnow/ping", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleIndexNowPing)))))
	s.mux.Handle("POST "+adminPath+"/seo/cf-purge", seoLimiter.Middleware(adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandleCFPurge)))))
	s.mux.Handle("POST "+adminPath+"/seo/preview", adminH.RequireAuth(adminH.RequireCSRF(http.HandlerFunc(s.seoAdminH.HandlePreview))))
}

// StartBackgroundWorkers launches headless setup (if configured), analytics batching,
// telemetry SSE publisher, scheduled post publisher, and construct healthchecks.
func (s *Server) StartBackgroundWorkers(ctx context.Context) error {
	if s.setupSvc != nil {
		if err := s.setupSvc.RunHeadlessAutoSetup(ctx, s.cfg); err != nil {
			return err
		}
	}
	if s.tracker != nil {
		go s.tracker.Run(ctx)
	}
	if s.collector != nil {
		s.collector.StartPublisher(ctx, 5*time.Second)
	}
	if s.constructSvc != nil && !s.cfg.DisableHealthchecks {
		hcEnabled := true
		if s.settingsRepo != nil {
			if v, err := s.settingsRepo.Get(ctx, "feature_healthchecks"); err == nil && v == "false" {
				hcEnabled = false
			}
		}
		if hcEnabled {
			s.constructSvc.StartHealthcheckWorker(ctx, s.cfg.HealthcheckInterval)
		}
	}
	if s.postSvc != nil || s.sessionRepo != nil {
		go s.runMaintenanceLoop(ctx)
	}
	if s.cfMgr != nil {
		go s.runCloudflareRefreshLoop(ctx)
	}
	if s.indexNowSvc != nil {
		go s.indexNowSvc.Run(ctx)
	}
	return nil
}

func (s *Server) runCloudflareRefreshLoop(ctx context.Context) {
	if s.cfMgr.Snapshot().Mode != cloudflare.ModeOff {
		_ = s.cfMgr.RefreshRanges(ctx)
	}
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.cfMgr.Snapshot().Mode != cloudflare.ModeOff {
				_ = s.cfMgr.RefreshRanges(ctx)
			}
		}
	}
}

func (s *Server) runMaintenanceLoop(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.postSvc != nil {
				_, _ = s.postSvc.PublishScheduled(ctx)
			}
			if s.sessionRepo != nil {
				_, _ = s.sessionRepo.DeleteExpired(ctx)
			}
		}
	}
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

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		s.logger.Info("shutting down http server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.httpSrv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-errCh
	}
}
