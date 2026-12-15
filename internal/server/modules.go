package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/module"
	accountsmod "github.com/simplecms/simplecms/internal/modules/accounts"
	analyticsmod "github.com/simplecms/simplecms/internal/modules/analytics"
	backgroundmod "github.com/simplecms/simplecms/internal/modules/background"
	cloudflaremod "github.com/simplecms/simplecms/internal/modules/cloudflare"
	commentsmod "github.com/simplecms/simplecms/internal/modules/comments"
	constructsmod "github.com/simplecms/simplecms/internal/modules/constructs"
	coremod "github.com/simplecms/simplecms/internal/modules/core"
	datalogsmod "github.com/simplecms/simplecms/internal/modules/datalogs"
	i18nmod "github.com/simplecms/simplecms/internal/modules/i18n"
	moderationmod "github.com/simplecms/simplecms/internal/modules/moderation"
	notificationsmod "github.com/simplecms/simplecms/internal/modules/notifications"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	reactionsmod "github.com/simplecms/simplecms/internal/modules/reactions"
	seomod "github.com/simplecms/simplecms/internal/modules/seo"
)

func (s *Server) setupModuleRegistry() {
	var migrator domain.ModuleMigrator
	if s.db != nil {
		migrator = s.db
	}

	var notFoundFn http.HandlerFunc
	if s.publicH != nil {
		notFoundFn = s.publicH.RenderNotFound
	}

	reg := module.NewRegistry(module.RegistryOptions{
		Settings: s.settingsRepo,
		Migrator: migrator,
		Vault:    s.vault,
		Bus:      s.bus,
		Logger:   s.logger,
	})

	adminPath := config.NormalizeAdminPath(s.cfg.AdminPath)
	var modulesAdminH *handler.ModulesAdminHandler
	if s.db != nil && s.renderer != nil {
		modulesAdminH = handler.NewModulesAdminHandler(s.renderer, reg, s.settingsRepo, s.auditRepo)
		modulesAdminH.SetAdminPath(adminPath)
		modulesAdminH.SetOnSync(func(syncCtx context.Context) {
			s.syncRBACPermissions(syncCtx)
		})
	}

	if err := reg.Register(coremod.New(coremod.Deps{
		DB:           s.db,
		MetricsToken: s.cfg.MetricsToken,
		Collector:    s.collector,
		SetupH:       s.setupH,
		PublicH:      s.publicH,
		AdminH:       s.adminH,
		ModulesH:     modulesAdminH,
		CLIH:         s.cliH,
		SSEH:         s.sseH,
		Turnstile:    s.turnstileSvc,
		SessionRepo:  s.sessionRepo,
		HealthFn:     s.handleHealth,
		StaticFilter: func(next http.Handler) http.Handler {
			return coremod.GuardBackgroundAsset(next, func() bool {
				return reg.IsEnabled("background")
			}, notFoundFn)
		},
	})); err != nil {
		s.logger.Error("failed to register core module", "error", err)
	}
	if err := reg.Register(datalogsmod.New(datalogsmod.Deps{
		Posts:   s.postSvc,
		PublicH: s.publicH,
		AdminH:  s.adminH,
	})); err != nil {
		s.logger.Error("failed to register datalogs module", "error", err)
	}
	if err := reg.Register(constructsmod.New(constructsmod.Deps{
		Constructs:          s.constructSvc,
		Settings:            s.settingsRepo,
		PublicH:             s.publicH,
		AdminH:              s.adminH,
		DisableHealthchecks: s.cfg.DisableHealthchecks,
		HealthcheckInterval: s.cfg.HealthcheckInterval,
	})); err != nil {
		s.logger.Error("failed to register constructs module", "error", err)
	}
	if err := reg.Register(analyticsmod.New(analyticsmod.Deps{
		Tracker: s.tracker,
	})); err != nil {
		s.logger.Error("failed to register analytics module", "error", err)
	}
	if err := reg.Register(seomod.New(seomod.Deps{
		SEOH:      s.seoH,
		SEOAdminH: s.seoAdminH,
		PublicH:   s.publicH,
		AdminH:    s.adminH,
		IndexNow:  s.indexNowSvc,
		Settings:  s.settingsRepo,
		Bus:       s.bus,
		BaseURL:   s.cfg.BaseURL,
	})); err != nil {
		s.logger.Error("failed to register seo module", "error", err)
	}
	if err := reg.Register(cloudflaremod.New(cloudflaremod.Deps{
		Manager:   s.cfMgr,
		CFHandler: s.cfHandler,
		AdminH:    s.adminH,
		Settings:  s.settingsRepo,
		Bus:       s.bus,
		Logger:    s.logger,
		BaseURL:   s.cfg.BaseURL,
	})); err != nil {
		s.logger.Error("failed to register cloudflare module", "error", err)
	}
	if err := reg.Register(i18nmod.New(i18nmod.Deps{
		PublicH: s.publicH,
		IsEnabled: func(modID string) bool {
			return reg.IsEnabled(modID)
		},
	})); err != nil {
		s.logger.Error("failed to register i18n module", "error", err)
	}
	if err := reg.Register(backgroundmod.New(backgroundmod.Deps{
		UserGuard: s.accountsPubH,
		Handler:   s.bgH,
	})); err != nil {
		s.logger.Error("failed to register background module", "error", err)
	}
	if err := reg.Register(rbacmod.New(rbacmod.Deps{
		Guard: s.adminH,
		Roles: s.rbacAdminH,
	})); err != nil {
		s.logger.Error("failed to register rbac module", "error", err)
	}
	if err := reg.Register(accountsmod.New(accountsmod.Deps{
		Service:   s.accountsSvc,
		Guard:     s.adminH,
		PublicH:   s.accountsPubH,
		AdminH:    s.accountsAdmH,
		Turnstile: s.turnstileSvc,
	})); err != nil {
		s.logger.Error("failed to register accounts module", "error", err)
	}
	if err := reg.Register(moderationmod.New(moderationmod.Deps{
		Service:   s.moderationSvc,
		Guard:     s.adminH,
		UserGuard: s.accountsPubH,
		AdminH:    s.moderationAdmH,
		AuthorH:   s.moderationAuthH,
		Bus:       s.bus,
	})); err != nil {
		s.logger.Error("failed to register moderation module", "error", err)
	}
	if err := reg.Register(commentsmod.New(commentsmod.Deps{
		Service:   s.commentsSvc,
		Guard:     s.adminH,
		UserGuard: s.accountsPubH,
		PublicH:   s.commentsH,
		AdminH:    s.commentsH,
		Bus:       s.bus,
	})); err != nil {
		s.logger.Error("failed to register comments module", "error", err)
	}
	if err := reg.Register(reactionsmod.New(reactionsmod.Deps{
		Service:   s.reactionsSvc,
		Guard:     s.adminH,
		UserGuard: s.accountsPubH,
		PublicH:   s.reactionsH,
		AdminH:    s.reactionsH,
	})); err != nil {
		s.logger.Error("failed to register reactions module", "error", err)
	}
	if err := reg.Register(notificationsmod.New(notificationsmod.Deps{
		Service:   s.notificationsSvc,
		UserGuard: s.accountsPubH,
		Handler:   s.notificationsH,
		Bus:       s.bus,
	})); err != nil {
		s.logger.Error("failed to register notifications module", "error", err)
	}

	tsConfigured := strings.TrimSpace(s.cfg.TurnstileSiteKey) != "" && strings.TrimSpace(s.cfg.TurnstileSecret) != ""
	ctx := context.Background()
	if err := reg.Configure(ctx, module.ConfigureOptions{
		Preset:              s.cfg.Preset,
		ExplicitModules:     s.cfg.Modules,
		CloudflareMode:      s.cfg.CloudflareMode,
		TurnstileConfigured: tsConfigured || (s.cfMgr != nil && s.cfMgr.Snapshot().Mode != cloudflare.ModeOff),
	}); err != nil {
		s.logger.Error("failed to configure module registry", "error", err)
	}

	if err := reg.RunMigrations(ctx); err != nil {
		s.logger.Error("failed to run module migrations", "error", err)
	}

	if s.setupH != nil {
		s.setupH.SetRegistry(reg)
	}
	if s.renderer != nil {
		s.renderer.SetModuleChecker(reg.IsEnabled)
	}
	if s.publicH != nil {
		s.publicH.SetModuleChecker(reg.IsEnabled)
	}
	if s.adminH != nil {
		s.adminH.SetModuleRegistry(reg)
	}
	if s.seoAdminH != nil {
		s.seoAdminH.SetModuleChecker(reg.IsEnabled)
	}
	if s.cfHandler != nil {
		s.cfHandler.SetModuleChecker(reg.IsEnabled)
	}
	if s.rbacAdminH != nil {
		s.rbacAdminH.SetModuleChecker(reg.IsEnabled)
	}
	if s.accountsPubH != nil {
		s.accountsPubH.SetModuleChecker(reg.IsEnabled)
	}
	if s.accountsAdmH != nil {
		s.accountsAdmH.SetModuleChecker(reg.IsEnabled)
	}
	if s.moderationAdmH != nil {
		s.moderationAdmH.SetModuleChecker(reg.IsEnabled)
	}
	if s.moderationAuthH != nil {
		s.moderationAuthH.SetModuleChecker(reg.IsEnabled)
	}
	if s.commentsH != nil {
		s.commentsH.SetModuleChecker(reg.IsEnabled)
	}
	if s.reactionsH != nil {
		s.reactionsH.SetModuleChecker(reg.IsEnabled)
	}
	if s.notificationsH != nil {
		s.notificationsH.SetModuleChecker(reg.IsEnabled)
	}
	if s.bgH != nil {
		s.bgH.SetModuleChecker(reg.IsEnabled)
	}

	if err := reg.MountRoutes(s.mux, adminPath, notFoundFn); err != nil {
		s.logger.Error("failed to mount module routes", "error", err)
	}

	s.registry = reg
	s.syncRBACPermissions(ctx)
}

func (s *Server) syncRBACPermissions(ctx context.Context) {
	if s.rbacSvc == nil || s.registry == nil || !s.registry.IsEnabled("rbac") {
		return
	}
	_ = s.rbacSvc.EnsureBootstrapAdminRoles(ctx)
	_ = s.rbacSvc.SyncModulePermissions(ctx, s.registry.AllPermissions())
}
