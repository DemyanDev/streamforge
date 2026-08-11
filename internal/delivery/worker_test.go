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
	"github.com/DemyanDev/streamforge/internal/signing"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

type signerFunc func(string, []byte, time.Time) (signing.Headers, error)

func (f signerFunc) Sign(eventID string, payload []byte, timestamp time.Time) (signing.Headers, error) {
	return f(eventID, payload, timestamp)
}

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

func TestDeliverOnceSignsExactPayloadAndProtectsProtocolHeaders(t *testing.T) {
	fixedTime := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	payload := []byte(`{"order_id":"42"}`)
	worker := NewWorker(nil, WorkerConfig{
		RequestTimeout: time.Second,
		MaxAttempts:    1,
		Signer: signerFunc(func(eventID string, gotPayload []byte, timestamp time.Time) (signing.Headers, error) {
			if eventID != "event-signed" {
				t.Fatalf("signer event id = %q", eventID)
			}
			if string(gotPayload) != string(payload) {
				t.Fatalf("signer payload = %q", gotPayload)
			}
			if !timestamp.Equal(fixedTime) {
				t.Fatalf("signer timestamp = %v", timestamp)
			}
			return signing.Headers{
				Signature: "v1=signed",
				Timestamp: "1786449600",
				KeyID:     "primary",
			}, nil
		}),
	}, nil)
	worker.now = func() time.Time { return fixedTime }
	worker.client = doerFunc(func(req *http.Request) (*http.Response, error) {
		if got := req.Header.Get(signing.HeaderSignature); got != "v1=signed" {
			t.Fatalf("signature header = %q", got)
		}
		if got := req.Header.Get(signing.HeaderTimestamp); got != "1786449600" {
			t.Fatalf("timestamp header = %q", got)
		}
		if got := req.Header.Get(signing.HeaderKeyID); got != "primary" {
			t.Fatalf("key id header = %q", got)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
	})

	item := &event.Event{
		ID:       "event-signed",
		Endpoint: "https://example.com/hook",
		Payload:  payload,
		Headers: map[string]string{
			signing.HeaderSignature: "caller-controlled",
			signing.HeaderTimestamp: "0",
			signing.HeaderKeyID:     "caller-key",
		},
	}
	item.MarkAttempt(fixedTime)
	if err := worker.deliverOnce(context.Background(), item); err != nil {
		t.Fatalf("deliverOnce() error = %v", err)
	}
}

func TestDeliverWithRetryDoesNotSendOrRetryWhenSigningFails(t *testing.T) {
	signErr := errors.New("key unavailable")
	worker := NewWorker(nil, WorkerConfig{
		RequestTimeout: time.Second,
		MaxAttempts:    5,
		Signer: signerFunc(func(string, []byte, time.Time) (signing.Headers, error) {
			return signing.Headers{}, signErr
		}),
	}, nil)
	worker.client = doerFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("HTTP request must not be sent when signing fails")
		return nil, nil
	})
	worker.wait = func(context.Context, time.Duration) error {
		t.Fatal("signing failures must not be retried")
		return nil
	}

	item := &event.Event{ID: "event-1", Endpoint: "https://example.com/hook", Payload: []byte(`{}`)}
	err := worker.deliverWithRetry(context.Background(), item)
	var typed *signatureError
	if !errors.As(err, &typed) || !errors.Is(err, signErr) {
		t.Fatalf("deliverWithRetry() error = %v", err)
	}
	if item.Attempts != 1 || item.Status != event.StatusFailed {
		t.Fatalf("attempts=%d status=%s", item.Attempts, item.Status)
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
