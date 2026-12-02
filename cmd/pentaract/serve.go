package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bryu234/pentaract-v2/internal/config"
	"github.com/bryu234/pentaract-v2/internal/httpapi"
	"github.com/bryu234/pentaract-v2/internal/storage"
	"github.com/bryu234/pentaract-v2/internal/telegram"
	"github.com/bryu234/pentaract-v2/internal/webui"
	"github.com/jackc/pgx/v5/pgxpool"
)

func serve(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger) error {
	masterKey, err := config.LoadMasterKey(cfg.MasterKeyFile)
	if err != nil {
		return err
	}
	botAPI := telegram.New(cfg.TelegramAPIURL)
	processor := &storage.Processor{DB: pool, Config: cfg, MasterKey: masterKey, Telegram: botAPI, Logger: logger}
	serverAPI := &httpapi.Server{DB: pool, Config: cfg, MasterKey: masterKey, Telegram: botAPI, Logger: logger}
	router := http.NewServeMux()
	router.Handle("/api/", serverAPI.Handler())
	router.Handle("/health/", serverAPI.Handler())
	router.Handle("/", webui.Handler())
	server := &http.Server{Addr: cfg.ListenAddress, Handler: router, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	runCtx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go processor.Run(runCtx)
	go func() {
		<-runCtx.Done()
		shutdownCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_ = server.Shutdown(shutdownCtx)
	}()
	logger.Info("Pentaract V2 listening", "address", cfg.ListenAddress)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
