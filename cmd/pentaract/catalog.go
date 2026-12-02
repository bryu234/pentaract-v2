package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"

	"github.com/bryu234/pentaract-v2/internal/config"
	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/bryu234/pentaract-v2/internal/database"
	"github.com/bryu234/pentaract-v2/internal/recovery"
	"github.com/bryu234/pentaract-v2/internal/telegram"
)

func runCatalogCommand(ctx context.Context, cfg config.Config, logger *slog.Logger, command string) error {
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = database.Migrate(ctx, pool); err != nil {
		return err
	}
	key, err := config.LoadMasterKey(cfg.MasterKeyFile)
	if err != nil {
		return err
	}
	tg := telegram.New(cfg.TelegramAPIURL)
	if command == "bot-logout" {
		var sealed []byte
		if err = pool.QueryRow(ctx, `SELECT bot_token_enc FROM telegram_settings WHERE id=1`).Scan(&sealed); err != nil {
			return err
		}
		token, err := cryptostore.OpenSecret(key, sealed)
		if err != nil {
			return err
		}
		return tg.Logout(ctx, string(token))
	}
	if command == "catalog-verify" {
		url := os.Getenv("RECOVERY_VERIFY_DATABASE_URL")
		if url == "" || url == cfg.DatabaseURL {
			return errors.New("distinct empty RECOVERY_VERIFY_DATABASE_URL required")
		}
		target, err := database.Open(ctx, url)
		if err != nil {
			return err
		}
		defer target.Close()
		if err = recovery.Verify(ctx, pool, target, tg, key); err != nil {
			return err
		}
		logger.Info("catalog imported and sample downloads verified")
		return nil
	}
	if command == "catalog-publish" {
		return recovery.Publish(ctx, pool, tg, key, cfg.SharedDir)
	}
	if command == "recovery-resume" {
		_, err = pool.Exec(ctx, `UPDATE recovery_status SET paused=false WHERE id=1`)
		return err
	}
	token := os.Getenv("RECOVERY_BOT_TOKEN")
	if token == "" {
		return errors.New("RECOVERY_BOT_TOKEN required")
	}
	path := os.Getenv("RECOVERY_FILE")
	chatID, err := strconv.ParseInt(os.Getenv("RECOVERY_CHAT_ID"), 10, 64)
	if err != nil {
		return errors.New("RECOVERY_CHAT_ID required")
	}
	if path == "" {
		path, err = tg.CatalogFile(ctx, token, chatID)
		if err != nil {
			return err
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	catalog, err := recovery.Decode(b, key)
	if err != nil {
		return err
	}
	if catalog.ChatID != chatID {
		return errors.New("catalog belongs to another chat")
	}
	return recovery.Restore(ctx, pool, catalog, key, token, tg)
}
