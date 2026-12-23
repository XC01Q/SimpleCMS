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
	"time"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/moderation"
	"github.com/simplecms/simplecms/internal/notifications"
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
	cfg       config.Config
	db        *sqlite.DB
	bus       *eventbus.Bus
	logger    *slog.Logger
	mux       *http.ServeMux
	httpSrv   *http.Server
	startedAt    time.Time
	workerMu     sync.Mutex
	shuttingDown bool
	bgWG         sync.WaitGroup
	cfPurgeSem   chan struct{}
	workerStop   context.CancelFunc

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
	rbacRepo      domain.RBACRepository
	rbacSvc       *rbac.Service
	accountsRepo  domain.AccountsRepository
	accountsSvc   *accounts.Service
	rbacAdminH       *handler.RBACAdminHandler
	accountsPubH     *handler.AccountsPublicHandler
	accountsAdmH     *handler.AccountsAdminHandler
	moderationRepo   domain.ModerationRepository
	moderationSvc    *moderation.Service
	moderationAdmH   *handler.ModerationAdminHandler
	moderationAuthH  *handler.ModerationAuthorHandler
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
	csrfMgr       *auth.CSRFManager
	setupSvc      *cms.SetupService
	postSvc       *cms.PostService
	constructSvc  *cms.ConstructService
	mediaSvc      *cms.MediaService
	backupSvc     *cms.BackupService
	tracker       *analytics.Tracker
	collector     *metrics.Collector
	renderer      *handler.TemplateRenderer
	registry      *module.Registry
	adminH        *handler.AdminHandler
	setupH        *handler.SetupHandler
	seoH          *handler.SEOHandler
	cliH          *handler.CLIHandler
	sseH          *handler.SSEHandler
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
		mux:        http.NewServeMux(),
		startedAt:  time.Now().UTC(),
		cfPurgeSem: make(chan struct{}, 4),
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

	s.registerRoutes()
	s.setupModuleRegistry()

	var coreHandler http.Handler = s.mux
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
func (s *Server) Registry() *module.Registry                   { return s.registry }
func (s *Server) RBACService() *rbac.Service                   { return s.rbacSvc }
func (s *Server) AccountsService() *accounts.Service       { return s.accountsSvc }
func (s *Server) ModerationService() *moderation.Service   { return s.moderationSvc }
func (s *Server) CommentsService() *comments.Service       { return s.commentsSvc }
func (s *Server) ReactionsService() *reactions.Service     { return s.reactionsSvc }
func (s *Server) NotificationsService() *notifications.Service { return s.notificationsSvc }

func (s *Server) registerRoutes() {
	if s.db == nil || s.renderer == nil {
		return
	}

	s.setupH = handler.NewSetupHandler(s.renderer, s.setupSvc, s.mediaSvc, s.csrfMgr, s.turnstileSvc)

	adminPath := config.NormalizeAdminPath(s.cfg.AdminPath)
	s.redirectSvc.SetAdminPath(adminPath)
	s.tracker.SetAdminPath(adminPath)

	s.seoH = handler.NewSEOHandler(s.cfg, s.settingsRepo, s.postSvc)
	s.seoH.SetExtras(s.constructSvc, s.mediaSvc)
	s.seoH.SetAdminPath(adminPath)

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
	adminH.SetAuthorizer(s.rbacSvc)
	adminH.SetAuditRepo(s.auditRepo)
	adminH.SetBaseURL(s.cfg.BaseURL)
	s.adminH = adminH

	s.rbacAdminH = handler.NewRBACAdminHandler(s.renderer, s.settingsRepo, s.rbacSvc)
	s.rbacAdminH.SetAdminPath(adminPath)

	s.accountsPubH = handler.NewAccountsPublicHandler(s.renderer, s.settingsRepo, s.accountsSvc, s.rbacSvc, s.mediaSvc, s.csrfMgr, s.turnstileSvc)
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
