package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/api"
	"github.com/anxhukumar/reattempt-ai/internal/config"
	"github.com/anxhukumar/reattempt-ai/internal/logging"
	"github.com/anxhukumar/reattempt-ai/internal/store"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

func main() {

	// Main context that is cancelled on SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	// Load configurations.
	cfg := config.Load()

	// Load logger.
	logger := logging.NewLogger(cfg)

	// Connect to Postgres and run SQL migrations.
	store, err := store.New(ctx, cfg.DbURL, cfg.MigrationsDir)
	if err != nil {
		logger.Error("Failed to initialize database store", "err", err)
		os.Exit(1)
	}
	defer store.Close()
	logger.Info("Database connected and migrations applied")

	// Initialize rate-limited TMS client and syncer.
	tmsClient := tms.NewDelliveryClient(cfg.TMSBaseURL, cfg.TMSAPIKey, logger)
	syncer := tms.NewSyncer(tmsClient, store, logger)

	// Run initial open-NDR backfill and backup polling loop in the background.
	go syncer.StartBackgroundSync(ctx)

	// Build API server + routes.
	apiSrv := api.NewServer(cfg, logger, store, syncer)
	serv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiSrv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErr := make(chan error, 1)

	go func() {
		logger.Info(fmt.Sprintf("Server running on port: %s", cfg.Port))
		if err := serv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case err := <-serverErr:
		if err != nil {
			logger.Error("Server failed", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("Shutting down server")

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()

		if err := serv.Shutdown(shutdownCtx); err != nil {
			logger.Error("Graceful shutdown failed", "err", err)
			os.Exit(1)
		}

		logger.Info("Server exited cleanly")
	}

}
