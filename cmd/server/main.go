package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/agent"
	"github.com/anxhukumar/reattempt-ai/internal/api"
	"github.com/anxhukumar/reattempt-ai/internal/config"
	"github.com/anxhukumar/reattempt-ai/internal/llm"
	"github.com/anxhukumar/reattempt-ai/internal/logging"
	"github.com/anxhukumar/reattempt-ai/internal/realtime"
	"github.com/anxhukumar/reattempt-ai/internal/store"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	logger := logging.NewLogger(cfg)

	store, err := store.New(ctx, cfg.DbURL, cfg.MigrationsDir)
	if err != nil {
		logger.Error("Failed to initialize database store", "err", err)
		os.Exit(1)
	}
	defer store.Close()
	logger.Info("Database connected and migrations applied")

	var tmsClient tms.TransportClient
	if cfg.TMSMode == "simulator" {
		logger.Info("Running in TMS_MODE=simulator")
		tmsClient = tms.NewSimulatorTMSClient()
	} else {
		tmsClient = tms.NewDelliveryClient(cfg.TMSBaseURL, cfg.TMSAPIKey, logger)
	}

	syncer := tms.NewSyncer(tmsClient, store, logger)
	if cfg.TMSMode == "dellivery" {
		go syncer.StartBackgroundSync(ctx)
	}

	llmRouter := llm.NewRouter(cfg.LLMProviders, cfg.USDToINR, cfg.MaxDailyLLMCalls, logger)
	broker := realtime.NewBroker()
	eng := agent.NewEngine(store, tmsClient, llmRouter, cfg, broker, logger)

	apiSrv := api.NewServer(cfg, logger, store, syncer, tmsClient, eng, broker, llmRouter)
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
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := serv.Shutdown(shutdownCtx); err != nil {
			logger.Error("Graceful shutdown failed", "err", err)
			os.Exit(1)
		}
		logger.Info("Server exited cleanly")
	}
}
