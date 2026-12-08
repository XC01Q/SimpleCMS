package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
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
		db, err := sqlite.Open(ctx, cfg.DBPath)
		if err != nil {
			logger.Error("failed to open sqlite database", "error", err, "path", cfg.DBPath)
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
		logger.Info("turnstile disabled in database", "db", cfg.DBPath)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sqlite.Open(ctx, cfg.DBPath)
	if err != nil {
		logger.Error("failed to open sqlite database", "error", err, "path", cfg.DBPath)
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
