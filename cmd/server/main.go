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
	"github.com/anxhukumar/reattempt-ai/internal/crypto"
	"github.com/anxhukumar/reattempt-ai/internal/llm"
	"github.com/anxhukumar/reattempt-ai/internal/logging"
	"github.com/anxhukumar/reattempt-ai/internal/realtime"
	"github.com/anxhukumar/reattempt-ai/internal/store"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

func main() {
	// Root context canceled on SIGINT/SIGTERM so background workers and HTTP shutdown coordinate.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Core config, structured logger, and Postgres connection (with migrations).
	cfg := config.Load()
	logger := logging.NewLogger(cfg)

	store, err := store.New(ctx, cfg.DbURL, cfg.MigrationsDir)
	if err != nil {
		logger.Error("Failed to initialize database store", "err", err)
		os.Exit(1)
	}
	defer store.Close()
	logger.Info("Database connected and migrations applied")

	// Select TMS adapter: in-memory simulator for offline/demo mode, Dellivery HTTP client otherwise.
	var tmsClient tms.TransportClient
	if cfg.TMSMode == "simulator" {
		logger.Info("Running in TMS_MODE=simulator")
		tmsClient = tms.NewSimulatorTMSClient()
	} else {
		tmsClient = tms.NewDelliveryClient(cfg.TMSBaseURL, cfg.TMSAPIKey, logger)
	}

	// Start background NDR polling/backfill only when talking to the live Dellivery TMS.
	syncer := tms.NewSyncer(tmsClient, store, logger)
	if cfg.TMSMode == "dellivery" {
		go syncer.StartBackgroundSync(ctx)
	}

	// Wire the AI stack: cipher, Postgres repo, multi-provider LLM router, SSE broker, and agent engine.
	cipher, err := crypto.NewCipher(cfg.EncryptionKey)
	if err != nil {
		logger.Error("Failed to initialize encryption cipher", "err", err)
		os.Exit(1)
	}
	agentRepo := agent.NewPostgresRepo(store)
	llmRouter := llm.NewRouter(cfg.LLMProviders, cfg.USDToINR, cfg.MaxDailyLLMCalls, logger)
	broker := realtime.NewBroker()
	eng := agent.NewEngine(agentRepo, tmsClient, llmRouter, cipher, broker, logger)

	// Build and start the HTTP server with bounded header timeouts.
	apiSrv := api.NewServer(cfg, logger, store, syncer, tmsClient, eng, broker, llmRouter)
	defer apiSrv.Close()
	serv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiSrv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	// Register SSE stream shutdown
	serv.RegisterOnShutdown(apiSrv.CloseStreams)

	serverErr := make(chan error, 1)
	go func() {
		logger.Info(fmt.Sprintf("Server running on port: %s", cfg.Port))
		if err := serv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
		close(serverErr)
	}()

	// Block until either the listener crashes or a shutdown signal arrives, then drain cleanly.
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
