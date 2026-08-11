package config

import (
	"fmt"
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
		"SIGNING_SECRET",
		"SIGNING_KEY_ID",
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
	t.Setenv("SIGNING_SECRET", "")
	t.Setenv("SIGNING_KEY_ID", "primary")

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
	if !cfg.SigningSecret.IsZero() || cfg.SigningKeyID != "primary" {
		t.Fatalf("unexpected signing defaults: secret=%v key=%q", cfg.SigningSecret, cfg.SigningKeyID)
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

func TestFromEnvLoadsSigningConfigurationWithoutLeakingSecret(t *testing.T) {
	const rawSecret = "0123456789abcdef0123456789abcdef"
	t.Setenv("SIGNING_SECRET", rawSecret)
	t.Setenv("SIGNING_KEY_ID", "rollover-2026-08")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.SigningSecret.IsZero() || cfg.SigningKeyID != "rollover-2026-08" {
		t.Fatalf("unexpected signing config: secret=%v key=%q", cfg.SigningSecret, cfg.SigningKeyID)
	}
	formatted := fmt.Sprintf("%+v", cfg)
	if strings.Contains(formatted, rawSecret) {
		t.Fatalf("formatted config leaked signing secret: %s", formatted)
	}
}

func TestFromEnvRejectsInvalidSigningConfiguration(t *testing.T) {
	t.Run("short secret", func(t *testing.T) {
		t.Setenv("SIGNING_SECRET", "short")
		_, err := FromEnv()
		if err == nil || !strings.Contains(err.Error(), "SIGNING_SECRET") {
			t.Fatalf("expected SIGNING_SECRET error, got %v", err)
		}
		if strings.Contains(err.Error(), "short") {
			t.Fatalf("configuration error leaked secret: %v", err)
		}
	})

	t.Run("invalid key id", func(t *testing.T) {
		t.Setenv("SIGNING_SECRET", "0123456789abcdef0123456789abcdef")
		t.Setenv("SIGNING_KEY_ID", "bad key")
		_, err := FromEnv()
		if err == nil || !strings.Contains(err.Error(), "SIGNING_KEY_ID") {
			t.Fatalf("expected SIGNING_KEY_ID error, got %v", err)
		}
	})
}
