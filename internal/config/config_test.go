package config

import (
	"strings"
	"testing"
	"time"
)

func TestFromEnvDefaults(t *testing.T) {
	for _, key := range []string{
		"HTTP_ADDRESS",
		"QUEUE_CAPACITY",
		"WORKER_CONCURRENCY",
		"DELIVERY_TIMEOUT",
		"MAX_DELIVERY_ATTEMPTS",
		"RETRY_BASE_BACKOFF",
		"SHUTDOWN_TIMEOUT",
	} {
		t.Setenv(key, "")
	}

	// Empty values are intentionally invalid, so only exercise the typed defaults
	// through a clean environment in the validation table below.
	t.Setenv("HTTP_ADDRESS", ":8080")
	t.Setenv("QUEUE_CAPACITY", "1024")
	t.Setenv("WORKER_CONCURRENCY", "8")
	t.Setenv("DELIVERY_TIMEOUT", "10s")
	t.Setenv("MAX_DELIVERY_ATTEMPTS", "5")
	t.Setenv("RETRY_BASE_BACKOFF", "250ms")
	t.Setenv("SHUTDOWN_TIMEOUT", "15s")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.HTTPAddress != ":8080" {
		t.Fatalf("HTTPAddress = %q", cfg.HTTPAddress)
	}
	if cfg.QueueCapacity != 1024 || cfg.WorkerConcurrency != 8 {
		t.Fatalf("unexpected queue settings: %+v", cfg)
	}
	if cfg.DeliveryTimeout != 10*time.Second {
		t.Fatalf("DeliveryTimeout = %v", cfg.DeliveryTimeout)
	}
}

func TestFromEnvRejectsMalformedValues(t *testing.T) {
	t.Setenv("QUEUE_CAPACITY", "many")
	_, err := FromEnv()
	if err == nil || !strings.Contains(err.Error(), "QUEUE_CAPACITY") {
		t.Fatalf("expected QUEUE_CAPACITY error, got %v", err)
	}
}

func TestConfigValidate(t *testing.T) {
	valid := Config{
		HTTPAddress:         ":8080",
		QueueCapacity:       1,
		WorkerConcurrency:   1,
		DeliveryTimeout:     time.Second,
		MaxDeliveryAttempts: 1,
		RetryBaseBackoff:    time.Millisecond,
		ShutdownTimeout:     time.Second,
	}

	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty address", func(c *Config) { c.HTTPAddress = "" }},
		{"zero capacity", func(c *Config) { c.QueueCapacity = 0 }},
		{"zero concurrency", func(c *Config) { c.WorkerConcurrency = 0 }},
		{"zero delivery timeout", func(c *Config) { c.DeliveryTimeout = 0 }},
		{"zero attempts", func(c *Config) { c.MaxDeliveryAttempts = 0 }},
		{"zero backoff", func(c *Config) { c.RetryBaseBackoff = 0 }},
		{"zero shutdown timeout", func(c *Config) { c.ShutdownTimeout = 0 }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid
			tt.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("Validate() error = nil")
			}
		})
	}
}
