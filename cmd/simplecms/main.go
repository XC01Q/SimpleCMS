package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/server"
	"github.com/simplecms/simplecms/internal/turnstile"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	cfg := config.Load()

	if len(os.Args) >= 2 && os.Args[1] == "origin-auth-token" {
		tok := cloudflare.DeriveOriginAuthToken(cfg.Secret)
		if tok == "" {
			logger.Error("SIMPLECMS_SECRET is required to derive X-Origin-Auth token")
			os.Exit(1)
		}
		fmt.Println(tok)
		return
	}

	if len(os.Args) >= 3 && os.Args[1] == "turnstile" && os.Args[2] == "disable" {
		ctx := context.Background()
		db, err := openAppDB(ctx, cfg)
		if err != nil {
			logger.Error("failed to open database", "error", err, "engine", cfg.DBEngine)
			os.Exit(1)
		}
		defer db.Close()
		if err := db.Migrate(ctx); err != nil {
			logger.Error("failed to migrate database", "error", err)
			os.Exit(1)
		}
		if err := turnstile.DisableInDB(ctx, sqlite.NewSettingsRepo(db), sqlite.NewAuditRepo(db)); err != nil {
			logger.Error("failed to disable turnstile", "error", err)
			os.Exit(1)
		}
		logger.Info("turnstile disabled in database", "engine", cfg.DBEngine)
		return
	}

	if len(os.Args) >= 3 && os.Args[1] == "2fa" && os.Args[2] == "reset" {
		fs := flag.NewFlagSet("2fa reset", flag.ExitOnError)
		username := fs.String("user", "", "username to reset 2FA for")
		_ = fs.Parse(os.Args[3:])
		if *username == "" {
			logger.Error("--user is required for 2fa reset")
			os.Exit(1)
		}
		ctx := context.Background()
		db, err := openAppDB(ctx, cfg)
		if err != nil {
			logger.Error("failed to open database", "error", err, "engine", cfg.DBEngine)
			os.Exit(1)
		}
		defer db.Close()
		if err := db.Migrate(ctx); err != nil {
			logger.Error("failed to migrate database", "error", err)
			os.Exit(1)
		}
		userRepo := sqlite.NewUserRepo(db)
		user, err := userRepo.GetByUsername(ctx, *username)
		if err != nil {
			logger.Error("failed to find user for 2fa reset", "user", *username, "error", err)
			os.Exit(1)
		}
		totpSvc := auth.NewTOTPService(sqlite.NewSecurityAuthRepo(db), sqlite.NewSettingsRepo(db), nil, sqlite.NewAuditRepo(db), "")
		totpSvc.SetSessionRepo(sqlite.NewSessionRepo(db))
		if err := totpSvc.ResetUser2FA(ctx, "cli", user.ID); err != nil {
			logger.Error("failed to reset 2fa", "user", *username, "error", err)
			os.Exit(1)
		}
		logger.Info("two-factor authentication reset", "user", user.Username)
		return
	}

	if len(os.Args) >= 3 && os.Args[1] == "ipallow" && os.Args[2] == "disable" {
		ctx := context.Background()
		db, err := openAppDB(ctx, cfg)
		if err != nil {
			logger.Error("failed to open database", "error", err, "engine", cfg.DBEngine)
			os.Exit(1)
		}
		defer db.Close()
		if err := db.Migrate(ctx); err != nil {
			logger.Error("failed to migrate database", "error", err)
			os.Exit(1)
		}
		if err := security.DisableInDB(ctx, sqlite.NewSettingsRepo(db), sqlite.NewAuditRepo(db)); err != nil {
			logger.Error("failed to disable admin IP allowlist", "error", err)
			os.Exit(1)
		}
		logger.Info("admin IP allowlist disabled in database")
		return
	}

	if len(os.Args) >= 3 && os.Args[1] == "admin-path" && os.Args[2] == "reset" {
		ctx := context.Background()
		db, err := openAppDB(ctx, cfg)
		if err != nil {
			logger.Error("failed to open database", "error", err, "engine", cfg.DBEngine)
			os.Exit(1)
		}
		defer db.Close()
		if err := db.Migrate(ctx); err != nil {
			logger.Error("failed to migrate database", "error", err)
			os.Exit(1)
		}
		settingsRepo := sqlite.NewSettingsRepo(db)
		if err := settingsRepo.SetMany(ctx, map[string]string{
			"admin_path":    "/_sysadmin",
			"admin_conceal": "false",
		}); err != nil {
			logger.Error("failed to reset admin path", "error", err)
			os.Exit(1)
		}
		_ = sqlite.NewAuditRepo(db).Record(ctx, &domain.AuditEntry{
			Actor:  "cli",
			Action: "admin_path_reset",
			Target: "admin_path",
			Status: "ok",
			Detail: "emergency CLI reset to default",
		})
		logger.Info("admin path reset to default", "admin_path", "/_sysadmin")
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := openAppDB(ctx, cfg)
	if err != nil {
		logger.Error("failed to open database", "error", err, "engine", cfg.DBEngine)
		os.Exit(1)
	}
	defer func() {
		if err := db.Close(); err != nil {
			logger.Error("failed to close database", "error", err)
		}
	}()

	if err := db.Migrate(ctx); err != nil {
		logger.Error("failed to run database migrations", "error", err)
		os.Exit(1)
	}

	bus := eventbus.New()
	defer bus.Close()

	srv := server.New(cfg, db, bus, logger)
	if err := srv.StartBackgroundWorkers(ctx); err != nil {
		logger.Error("failed to initialize background workers", "error", err)
		os.Exit(1)
	}

	if err := srv.Run(ctx); err != nil {
		logger.Error("server exited with error", "error", err)
		os.Exit(1)
	}

	logger.Info("simplecms shutdown complete")
}

func openAppDB(ctx context.Context, cfg config.Config) (*sqlite.DB, error) {
	if database.NormalizeEngine(cfg.DBEngine) == database.EngineSQLite {
		return sqlite.Open(ctx, cfg.DBPath)
	}
	return sqlite.OpenWithConfig(ctx, database.ConfigFromAppConfig(cfg))
}
