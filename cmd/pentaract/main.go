package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/bryu234/pentaract-v2/internal/config"
	"github.com/bryu234/pentaract-v2/internal/database"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger, os.Args[1:]); err != nil {
		logger.Error("command failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger, args []string) error {
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.EnsureDirectories(); err != nil {
		return err
	}
	ctx := context.Background()
	switch command {
	case "serve", "migrate":
		pool, err := database.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := database.Migrate(ctx, pool); err != nil {
			return err
		}
		if command == "migrate" {
			logger.Info("migrations applied")
			return nil
		}
		return serve(ctx, pool, cfg, logger)
	case "export-key":
		return exportKey(cfg)
	case "catalog-publish", "catalog-restore", "recovery-resume", "catalog-verify", "bot-logout":
		return runCatalogCommand(ctx, cfg, logger, command)
	case "migration-check", "migration-export", "migration-config", "migration-import", "backup-db":
		return migrationCommand(ctx, cfg, logger, command)
	case "backup":
		return backup(ctx, cfg, logger)
	case "restore":
		return restore(ctx, cfg, logger)
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

func exportKey(cfg config.Config) error {
	key, err := config.LoadMasterKey(cfg.MasterKeyFile)
	if err != nil {
		return err
	}
	out := os.Getenv("KEY_OUTPUT")
	if out == "" {
		return errors.New("KEY_OUTPUT required")
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(key))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return migrationOwner(out)
}
