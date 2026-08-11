package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/DemyanDev/streamforge/internal/signing"
)

const (
	defaultHTTPAddress       = ":8080"
	defaultQueueCapacity     = 1024
	defaultWorkerConcurrency = 8
	defaultDeliveryTimeout   = 10 * time.Second
	defaultMaxAttempts       = 5
	defaultRetryBaseBackoff  = 250 * time.Millisecond
	defaultShutdownTimeout   = 15 * time.Second
	defaultSigningKeyID      = "primary"
	maximumWorkerConcurrency = 256
	maximumQueueCapacity     = 1_000_000
)

type Config struct {
	HTTPAddress         string
	QueueCapacity       int
	WorkerConcurrency   int
	DeliveryTimeout     time.Duration
	MaxDeliveryAttempts int
	RetryBaseBackoff    time.Duration
	ShutdownTimeout     time.Duration
	SigningSecret       signing.Secret
	SigningKeyID        string
}

func FromEnv() (Config, error) {
	cfg := Config{
		HTTPAddress:         envOrDefault("HTTP_ADDRESS", defaultHTTPAddress),
		QueueCapacity:       defaultQueueCapacity,
		WorkerConcurrency:   defaultWorkerConcurrency,
		DeliveryTimeout:     defaultDeliveryTimeout,
		MaxDeliveryAttempts: defaultMaxAttempts,
		RetryBaseBackoff:    defaultRetryBaseBackoff,
		ShutdownTimeout:     defaultShutdownTimeout,
		SigningKeyID:        envOrDefault("SIGNING_KEY_ID", defaultSigningKeyID),
	}

	var err error
	if cfg.QueueCapacity, err = intFromEnv("QUEUE_CAPACITY", defaultQueueCapacity); err != nil {
		return Config{}, err
	}
	if cfg.WorkerConcurrency, err = intFromEnv("WORKER_CONCURRENCY", defaultWorkerConcurrency); err != nil {
		return Config{}, err
	}
	if cfg.DeliveryTimeout, err = durationFromEnv("DELIVERY_TIMEOUT", defaultDeliveryTimeout); err != nil {
		return Config{}, err
	}
	if cfg.MaxDeliveryAttempts, err = intFromEnv("MAX_DELIVERY_ATTEMPTS", defaultMaxAttempts); err != nil {
		return Config{}, err
	}
	if cfg.RetryBaseBackoff, err = durationFromEnv("RETRY_BASE_BACKOFF", defaultRetryBaseBackoff); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationFromEnv("SHUTDOWN_TIMEOUT", defaultShutdownTimeout); err != nil {
		return Config{}, err
	}
	if raw, ok := os.LookupEnv("SIGNING_SECRET"); ok && raw != "" {
		cfg.SigningSecret, err = signing.ParseSecret(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse SIGNING_SECRET: %w", err)
		}
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if c.HTTPAddress == "" {
		return errors.New("HTTP_ADDRESS must not be empty")
	}
	if c.QueueCapacity < 1 || c.QueueCapacity > maximumQueueCapacity {
		return fmt.Errorf("QUEUE_CAPACITY must be between 1 and %d", maximumQueueCapacity)
	}
	if c.WorkerConcurrency < 1 || c.WorkerConcurrency > maximumWorkerConcurrency {
		return fmt.Errorf("WORKER_CONCURRENCY must be between 1 and %d", maximumWorkerConcurrency)
	}
	if c.DeliveryTimeout <= 0 {
		return errors.New("DELIVERY_TIMEOUT must be positive")
	}
	if c.MaxDeliveryAttempts < 1 || c.MaxDeliveryAttempts > 100 {
		return errors.New("MAX_DELIVERY_ATTEMPTS must be between 1 and 100")
	}
	if c.RetryBaseBackoff <= 0 {
		return errors.New("RETRY_BASE_BACKOFF must be positive")
	}
	if c.ShutdownTimeout <= 0 {
		return errors.New("SHUTDOWN_TIMEOUT must be positive")
	}
	if !c.SigningSecret.IsZero() {
		if err := signing.ValidateKeyID(c.SigningKeyID); err != nil {
			return fmt.Errorf("SIGNING_KEY_ID: %w", err)
		}
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func intFromEnv(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return value, nil
}

func durationFromEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return value, nil
}
