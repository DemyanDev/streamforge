package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DemyanDev/streamforge/internal/event"
	"github.com/DemyanDev/streamforge/internal/queue"
)

type enqueueFunc func(context.Context, *event.Event) error

func (f enqueueFunc) Enqueue(ctx context.Context, item *event.Event) error {
	return f(ctx, item)
}

func TestCreateEvent(t *testing.T) {
	now := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	var accepted *event.Event
	server := NewServer(enqueueFunc(func(_ context.Context, item *event.Event) error {
		accepted = item
		return nil
	}), nil)
	server.now = func() time.Time { return now }

	body := `{"tenant_id":"acme","endpoint":"https://example.com/hook","payload":{"order_id":"42"},"headers":{"X-Topic":"orders.created"}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if accepted == nil || accepted.TenantID != "acme" {
		t.Fatalf("accepted = %+v", accepted)
	}
	var response createEventResponse
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.ID != accepted.ID || !response.CreatedAt.Equal(now) {
		t.Fatalf("response = %+v", response)
	}
}

func TestCreateEventValidation(t *testing.T) {
	tests := []struct {
		name string
		body string
		code int
	}{
		{"malformed", `{`, http.StatusBadRequest},
		{"unknown field", `{"tenant_id":"a","endpoint":"https://example.com","payload":{},"extra":true}`, http.StatusBadRequest},
		{"missing tenant", `{"endpoint":"https://example.com","payload":{}}`, http.StatusUnprocessableEntity},
		{"bad endpoint", `{"tenant_id":"a","endpoint":"file:///etc/passwd","payload":{}}`, http.StatusUnprocessableEntity},
		{"missing payload", `{"tenant_id":"a","endpoint":"https://example.com"}`, http.StatusUnprocessableEntity},
	}
	server := NewServer(enqueueFunc(func(context.Context, *event.Event) error { return nil }), nil)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, req)
			if rec.Code != tt.code {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tt.code, rec.Body.String())
			}
		})
	}
}

func TestCreateEventQueueClosed(t *testing.T) {
	server := NewServer(enqueueFunc(func(context.Context, *event.Event) error {
		return queue.ErrClosed
	}), nil)
	body := `{"tenant_id":"acme","endpoint":"https://example.com/hook","payload":{}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCreateEventInternalQueueError(t *testing.T) {
	server := NewServer(enqueueFunc(func(context.Context, *event.Event) error {
		return errors.New("database unavailable")
	}), nil)
	body := `{"tenant_id":"acme","endpoint":"https://example.com/hook","payload":{}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHealthAndReadiness(t *testing.T) {
	server := NewServer(enqueueFunc(func(context.Context, *event.Event) error { return nil }), nil)
	for _, path := range []string{"/healthz", "/readyz"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d", path, rec.Code)
		}
	}
}
