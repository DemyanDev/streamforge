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

	"github.com/DemyanDev/streamforge/internal/config"
	"github.com/DemyanDev/streamforge/internal/delivery"
	"github.com/DemyanDev/streamforge/internal/httpapi"
	"github.com/DemyanDev/streamforge/internal/queue"
	"github.com/DemyanDev/streamforge/internal/signing"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.FromEnv()
	if err != nil {
		logger.Error("load configuration", "error", err)
		os.Exit(1)
	}

	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	events := queue.NewMemory(cfg.QueueCapacity)
	var requestSigner delivery.RequestSigner
	if !cfg.SigningSecret.IsZero() {
		configuredSigner, signerErr := signing.NewSigner(cfg.SigningSecret, cfg.SigningKeyID)
		if signerErr != nil {
			logger.Error("configure request signing", "error", signerErr)
			os.Exit(1)
		}
		requestSigner = configuredSigner
		logger.Info("webhook request signing enabled", "key_id", cfg.SigningKeyID)
	}
	worker := delivery.NewWorker(events, delivery.WorkerConfig{
		Concurrency:    cfg.WorkerConcurrency,
		RequestTimeout: cfg.DeliveryTimeout,
		MaxAttempts:    cfg.MaxDeliveryAttempts,
		BaseBackoff:    cfg.RetryBaseBackoff,
		Signer:         requestSigner,
	}, logger)

	workerDone := make(chan error, 1)
	go func() {
		workerDone <- worker.Run(rootCtx)
	}()

	api := httpapi.NewServer(events, logger)
	server := &http.Server{
		Addr:              cfg.HTTPAddress,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverDone := make(chan error, 1)
	go func() {
		logger.Info("http server started", "address", cfg.HTTPAddress)
		serverDone <- server.ListenAndServe()
	}()

	select {
	case <-rootCtx.Done():
		logger.Info("shutdown requested")
	case err = <-serverDone:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server failed", "error", err)
		}
		stop()
	case err = <-workerDone:
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("delivery worker failed", "error", err)
		}
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful http shutdown", "error", err)
	}
	events.Close()
	logger.Info("streamforge stopped")
}
