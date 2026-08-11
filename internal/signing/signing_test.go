package signing

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func mustSecret(t *testing.T) Secret {
	t.Helper()
	secret, err := ParseSecret(testSecret)
	if err != nil {
		t.Fatalf("ParseSecret() error = %v", err)
	}
	return secret
}

func TestSignerKnownVector(t *testing.T) {
	secret := mustSecret(t)
	signer, err := NewSigner(secret, "key-2026-08")
	if err != nil {
		t.Fatalf("NewSigner() error = %v", err)
	}
	timestamp := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	headers, err := signer.Sign("event-123", []byte(`{"order_id":"42"}`), timestamp)
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}

	const expected = "v1=48f8b1d94319382b4c16852d81e13255780df99293311de7c441006e8078d7c7"
	if headers.Signature != expected {
		t.Fatalf("Signature = %q, want %q", headers.Signature, expected)
	}
	if headers.Timestamp != "1786449600" {
		t.Fatalf("Timestamp = %q", headers.Timestamp)
	}
	if headers.KeyID != "key-2026-08" {
		t.Fatalf("KeyID = %q", headers.KeyID)
	}
}

func TestSignAndVerify(t *testing.T) {
	secret := mustSecret(t)
	signer, err := NewSigner(secret, "primary")
	if err != nil {
		t.Fatalf("NewSigner() error = %v", err)
	}
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	payload := []byte(`{"ok":true}`)
	headers, err := signer.Sign("event-1", payload, now.Add(-time.Minute))
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}
	if err := Verify(secret, "primary", "event-1", payload, headers, now, VerificationPolicy{}); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
}

func TestVerifyRejectsTampering(t *testing.T) {
	secret := mustSecret(t)
	signer, err := NewSigner(secret, "primary")
	if err != nil {
		t.Fatalf("NewSigner() error = %v", err)
	}
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	payload := []byte(`{"ok":true}`)
	headers, err := signer.Sign("event-1", payload, now)
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}

	tests := []struct {
		name    string
		eventID string
		payload []byte
		mutate  func(*Headers)
		want    error
	}{
		{"payload", "event-1", []byte(`{"ok":false}`), func(*Headers) {}, ErrInvalidSignature},
		{"event id", "event-2", payload, func(*Headers) {}, ErrInvalidSignature},
		{"key id", "event-1", payload, func(h *Headers) { h.KeyID = "secondary" }, ErrUnexpectedKeyID},
		{"digest", "event-1", payload, func(h *Headers) { h.Signature = strings.Repeat("0", 64) }, ErrInvalidSignature},
		{"version", "event-1", payload, func(h *Headers) { h.Signature = "v2=" + strings.Repeat("0", 64) }, ErrUnsupportedVersion},
		{"empty signature", "event-1", payload, func(h *Headers) { h.Signature = "" }, ErrMissingSignature},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate := headers
			tt.mutate(&candidate)
			err := Verify(secret, "primary", tt.eventID, tt.payload, candidate, now, VerificationPolicy{})
			if !errors.Is(err, tt.want) {
				t.Fatalf("Verify() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestVerifyTimestampPolicy(t *testing.T) {
	secret := mustSecret(t)
	signer, err := NewSigner(secret, "primary")
	if err != nil {
		t.Fatalf("NewSigner() error = %v", err)
	}
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	policy := VerificationPolicy{MaxAge: 2 * time.Minute, MaxFutureSkew: 10 * time.Second}

	tests := []struct {
		name      string
		timestamp time.Time
		want      error
	}{
		{"inside window", now.Add(-2 * time.Minute), nil},
		{"expired", now.Add(-2*time.Minute - time.Second), ErrTimestampExpired},
		{"future inside skew", now.Add(10 * time.Second), nil},
		{"future outside skew", now.Add(11 * time.Second), ErrTimestampInFuture},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers, signErr := signer.Sign("event-1", []byte(`{}`), tt.timestamp)
			if signErr != nil {
				t.Fatalf("Sign() error = %v", signErr)
			}
			err := Verify(secret, "primary", "event-1", []byte(`{}`), headers, now, policy)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Verify() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSecretValidationAndRedaction(t *testing.T) {
	if _, err := ParseSecret("too-short"); !errors.Is(err, ErrSecretTooShort) {
		t.Fatalf("short secret error = %v", err)
	}
	if _, err := ParseSecret(strings.Repeat("x", maximumSecretBytes+1)); !errors.Is(err, ErrSecretTooLong) {
		t.Fatalf("long secret error = %v", err)
	}

	secret := mustSecret(t)
	for name, formatted := range map[string]string{
		"string":    fmt.Sprint(secret),
		"go-syntax": fmt.Sprintf("%#v", secret),
	} {
		if strings.Contains(formatted, testSecret) || formatted != redactedSecretDisplay {
			t.Fatalf("%s formatting leaked secret: %q", name, formatted)
		}
	}

	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	logger.Info("configured", "secret", secret)
	if strings.Contains(output.String(), testSecret) || !strings.Contains(output.String(), redactedSecretDisplay) {
		t.Fatalf("structured log leaked secret: %s", output.String())
	}
}

func TestKeyIDValidation(t *testing.T) {
	valid := []string{"primary", "key-2026-08", "tenant_1.prod"}
	for _, keyID := range valid {
		if err := ValidateKeyID(keyID); err != nil {
			t.Fatalf("ValidateKeyID(%q) error = %v", keyID, err)
		}
	}
	invalid := []string{"", "contains space", "slash/key", strings.Repeat("x", maximumKeyIDBytes+1)}
	for _, keyID := range invalid {
		if err := ValidateKeyID(keyID); !errors.Is(err, ErrInvalidKeyID) {
			t.Fatalf("ValidateKeyID(%q) error = %v", keyID, err)
		}
	}
}

func TestHeadersHTTPRoundTrip(t *testing.T) {
	want := Headers{Signature: "v1=abc", Timestamp: "123", KeyID: "primary"}
	header := make(http.Header)
	want.Apply(header)
	if got := HeadersFromHTTP(header); got != want {
		t.Fatalf("HeadersFromHTTP() = %+v, want %+v", got, want)
	}
}

func TestSignerInputValidation(t *testing.T) {
	secret := mustSecret(t)
	signer, err := NewSigner(secret, "primary")
	if err != nil {
		t.Fatalf("NewSigner() error = %v", err)
	}
	if _, err := signer.Sign("", []byte(`{}`), time.Now()); !errors.Is(err, ErrMissingEventID) {
		t.Fatalf("missing event id error = %v", err)
	}
	if _, err := signer.Sign("event", []byte(`{}`), time.Time{}); !errors.Is(err, ErrZeroTimestamp) {
		t.Fatalf("zero timestamp error = %v", err)
	}
	if _, err := NewSigner(secret, "bad key"); !errors.Is(err, ErrInvalidKeyID) {
		t.Fatalf("invalid key id error = %v", err)
	}
}
