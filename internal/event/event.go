package event

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/DemyanDev/streamforge/internal/signing"
)

const (
	MaxPayloadBytes = 1 << 20
	MaxHeaderCount  = 32
	MaxHeaderBytes  = 16 << 10
)

var (
	ErrInvalidTenantID = errors.New("tenant_id is required")
	ErrInvalidEndpoint = errors.New("endpoint must be an absolute http or https URL")
	ErrEmptyPayload    = errors.New("payload is required")
	ErrPayloadTooLarge = errors.New("payload exceeds 1 MiB")
	ErrTooManyHeaders  = errors.New("too many headers")
	ErrHeadersTooLarge = errors.New("headers exceed 16 KiB")
)

var reservedHeaderNames = map[string]struct{}{
	"content-length":                         {},
	"content-type":                           {},
	"host":                                   {},
	"user-agent":                             {},
	"x-streamforge-attempt":                  {},
	"x-streamforge-event-id":                 {},
	strings.ToLower(signing.HeaderKeyID):     {},
	strings.ToLower(signing.HeaderSignature): {},
	strings.ToLower(signing.HeaderTimestamp): {},
}

type Status string

const (
	StatusPending    Status = "pending"
	StatusDelivering Status = "delivering"
	StatusDelivered  Status = "delivered"
	StatusFailed     Status = "failed"
)

type Event struct {
	ID            string            `json:"id"`
	TenantID      string            `json:"tenant_id"`
	Endpoint      string            `json:"endpoint"`
	Payload       []byte            `json:"payload"`
	Headers       map[string]string `json:"headers,omitempty"`
	Status        Status            `json:"status"`
	Attempts      int               `json:"attempts"`
	LastError     string            `json:"last_error,omitempty"`
	NextAttemptAt time.Time         `json:"next_attempt_at,omitempty"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

type NewInput struct {
	TenantID string
	Endpoint string
	Payload  []byte
	Headers  map[string]string
}

func New(input NewInput, now time.Time) (*Event, error) {
	if strings.TrimSpace(input.TenantID) == "" {
		return nil, ErrInvalidTenantID
	}
	if err := validateEndpoint(input.Endpoint); err != nil {
		return nil, err
	}
	if len(input.Payload) == 0 {
		return nil, ErrEmptyPayload
	}
	if len(input.Payload) > MaxPayloadBytes {
		return nil, ErrPayloadTooLarge
	}
	if err := validateHeaders(input.Headers); err != nil {
		return nil, err
	}

	id, err := randomID()
	if err != nil {
		return nil, fmt.Errorf("generate event id: %w", err)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	return &Event{
		ID:        id,
		TenantID:  strings.TrimSpace(input.TenantID),
		Endpoint:  input.Endpoint,
		Payload:   append([]byte(nil), input.Payload...),
		Headers:   cloneHeaders(input.Headers),
		Status:    StatusPending,
		CreatedAt: now.UTC(),
		UpdatedAt: now.UTC(),
	}, nil
}

func (e *Event) MarkAttempt(now time.Time) {
	e.Attempts++
	e.Status = StatusDelivering
	e.LastError = ""
	e.UpdatedAt = now.UTC()
}

func (e *Event) MarkDelivered(now time.Time) {
	e.Status = StatusDelivered
	e.LastError = ""
	e.NextAttemptAt = time.Time{}
	e.UpdatedAt = now.UTC()
}

func (e *Event) MarkRetry(err error, nextAttempt time.Time, now time.Time) {
	e.Status = StatusPending
	e.LastError = errorString(err)
	e.NextAttemptAt = nextAttempt.UTC()
	e.UpdatedAt = now.UTC()
}

func (e *Event) MarkFailed(err error, now time.Time) {
	e.Status = StatusFailed
	e.LastError = errorString(err)
	e.NextAttemptAt = time.Time{}
	e.UpdatedAt = now.UTC()
}

func validateEndpoint(raw string) error {
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ErrInvalidEndpoint
	}
	return nil
}

func validateHeaders(headers map[string]string) error {
	if len(headers) > MaxHeaderCount {
		return ErrTooManyHeaders
	}
	total := 0
	for key, value := range headers {
		if !validHeaderName(key) {
			return fmt.Errorf("invalid header name %q", key)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("invalid header value for %q", key)
		}
		total += len(key) + len(value)
	}
	if total > MaxHeaderBytes {
		return ErrHeadersTooLarge
	}
	return nil
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	if _, reserved := reservedHeaderNames[strings.ToLower(name)]; reserved {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !isTokenCharacter(name[i]) {
			return false
		}
	}
	return true
}

func isTokenCharacter(value byte) bool {
	if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' {
		return true
	}
	switch value {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

func randomID() (string, error) {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(data[:]), nil
}

func cloneHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	copy := make(map[string]string, len(headers))
	for key, value := range headers {
		copy[http.CanonicalHeaderKey(key)] = value
	}
	return copy
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
