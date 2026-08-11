package delivery

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DemyanDev/streamforge/internal/event"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

func TestDeliverWithRetrySucceeds(t *testing.T) {
	worker := NewWorker(nil, WorkerConfig{
		RequestTimeout: time.Second,
		MaxAttempts:    3,
		BaseBackoff:    time.Millisecond,
	}, nil)

	requests := 0
	worker.client = doerFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if got := req.Header.Get("X-StreamForge-Event-ID"); got != "event-1" {
			t.Fatalf("event header = %q", got)
		}
		status := http.StatusServiceUnavailable
		if requests == 2 {
			status = http.StatusNoContent
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("temporary"))}, nil
	})
	worker.wait = func(context.Context, time.Duration) error { return nil }

	item := &event.Event{ID: "event-1", Endpoint: "https://example.com/hook", Payload: []byte(`{"ok":true}`)}
	if err := worker.deliverWithRetry(context.Background(), item); err != nil {
		t.Fatalf("deliverWithRetry() error = %v", err)
	}
	if requests != 2 || item.Attempts != 2 {
		t.Fatalf("requests=%d attempts=%d", requests, item.Attempts)
	}
	if item.Status != event.StatusDelivered {
		t.Fatalf("status = %s", item.Status)
	}
}

func TestDeliverWithRetryDoesNotRetryClientError(t *testing.T) {
	worker := NewWorker(nil, WorkerConfig{RequestTimeout: time.Second, MaxAttempts: 5}, nil)
	requests := 0
	worker.client = doerFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader("invalid"))}, nil
	})
	worker.wait = func(context.Context, time.Duration) error {
		t.Fatal("wait must not be called")
		return nil
	}

	item := &event.Event{Endpoint: "https://example.com/hook", Payload: []byte(`{}`)}
	err := worker.deliverWithRetry(context.Background(), item)
	if err == nil {
		t.Fatal("deliverWithRetry() error = nil")
	}
	if requests != 1 || item.Status != event.StatusFailed {
		t.Fatalf("requests=%d status=%s", requests, item.Status)
	}
}

func TestDeliverWithRetryRetriesTransportErrors(t *testing.T) {
	worker := NewWorker(nil, WorkerConfig{RequestTimeout: time.Second, MaxAttempts: 2, BaseBackoff: time.Millisecond}, nil)
	requests := 0
	worker.client = doerFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, errors.New("connection reset")
	})
	worker.wait = func(context.Context, time.Duration) error { return nil }

	item := &event.Event{Endpoint: "https://example.com/hook", Payload: []byte(`{}`)}
	err := worker.deliverWithRetry(context.Background(), item)
	if err == nil || requests != 2 {
		t.Fatalf("error=%v requests=%d", err, requests)
	}
}

func TestExponentialBackoff(t *testing.T) {
	base := 100 * time.Millisecond
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{1, 100 * time.Millisecond},
		{2, 200 * time.Millisecond},
		{3, 400 * time.Millisecond},
		{20, 102400 * time.Millisecond},
	}
	for _, tt := range tests {
		if got := exponentialBackoff(base, tt.attempt); got != tt.want {
			t.Fatalf("attempt %d: got %v want %v", tt.attempt, got, tt.want)
		}
	}
}
