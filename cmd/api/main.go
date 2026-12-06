package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/treatment-plus/treatment-plus-be/internal/bootstrap"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/logger"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}
	log := logger.New(cfg.App.LogLevel, cfg.App.LogFormat)

	ctx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	api, err := bootstrap.NewAPI(ctx, cfg, log)
	cancel()
	if err != nil {
		log.Error("bootstrap api failed", "error", err)
		os.Exit(1)
	}
	defer api.Close()

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server listening",
			"addr", cfg.HTTP.Addr,
			"env", cfg.App.Env,
			"version", cfg.App.Version,
		)
		if err := api.Server.HTTP.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Error("http server failed", "error", err)
		api.Close()
		os.Exit(1)
	case <-stop:
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer shutdownCancel()
	log.Info("shutting down")
	if err := api.Server.HTTP.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
		api.Close()
		os.Exit(1)
	}
}
