package event

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	item, err := New(NewInput{
		TenantID: " tenant-a ",
		Endpoint: "https://example.com/webhook",
		Payload:  []byte(`{"message":"hello"}`),
		Headers:  map[string]string{"x-request-source": "test"},
	}, now)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if len(item.ID) != 32 {
		t.Fatalf("ID length = %d", len(item.ID))
	}
	if item.TenantID != "tenant-a" {
		t.Fatalf("TenantID = %q", item.TenantID)
	}
	if item.Status != StatusPending || !item.CreatedAt.Equal(now) {
		t.Fatalf("unexpected state: %+v", item)
	}
	if item.Headers["X-Request-Source"] != "test" {
		t.Fatalf("headers = %#v", item.Headers)
	}
}

func TestNewValidation(t *testing.T) {
	valid := NewInput{
		TenantID: "tenant-a",
		Endpoint: "https://example.com/webhook",
		Payload:  []byte(`{}`),
	}
	tests := []struct {
		name   string
		mutate func(*NewInput)
		want   error
	}{
		{"tenant", func(input *NewInput) { input.TenantID = " " }, ErrInvalidTenantID},
		{"endpoint scheme", func(input *NewInput) { input.Endpoint = "ftp://example.com" }, ErrInvalidEndpoint},
		{"relative endpoint", func(input *NewInput) { input.Endpoint = "/hook" }, ErrInvalidEndpoint},
		{"empty payload", func(input *NewInput) { input.Payload = nil }, ErrEmptyPayload},
		{"large payload", func(input *NewInput) { input.Payload = make([]byte, MaxPayloadBytes+1) }, ErrPayloadTooLarge},
		{"reserved header", func(input *NewInput) { input.Headers = map[string]string{"Host": "evil.example"} }, nil},
		{"reserved event id", func(input *NewInput) { input.Headers = map[string]string{"x-streamforge-event-id": "forged"} }, nil},
		{"reserved signature", func(input *NewInput) { input.Headers = map[string]string{"X-StreamForge-Signature": "forged"} }, nil},
		{"reserved timestamp", func(input *NewInput) { input.Headers = map[string]string{"X-StreamForge-Timestamp": "0"} }, nil},
		{"reserved key id", func(input *NewInput) { input.Headers = map[string]string{"X-StreamForge-Key-Id": "forged"} }, nil},
		{"header with whitespace", func(input *NewInput) { input.Headers = map[string]string{"X Bad": "value"} }, nil},
		{"multiline header", func(input *NewInput) { input.Headers = map[string]string{"X-Test": "ok\r\nbad"} }, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := valid
			tt.mutate(&input)
			_, err := New(input, time.Now())
			if err == nil {
				t.Fatal("New() error = nil")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("New() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestNewRejectsTooManyHeaders(t *testing.T) {
	headers := make(map[string]string, MaxHeaderCount+1)
	for i := 0; i <= MaxHeaderCount; i++ {
		headers["X-Test-"+strings.Repeat("A", i)] = "value"
	}
	_, err := New(NewInput{
		TenantID: "tenant",
		Endpoint: "https://example.com",
		Payload:  []byte(`{}`),
		Headers:  headers,
	}, time.Now())
	if !errors.Is(err, ErrTooManyHeaders) {
		t.Fatalf("New() error = %v", err)
	}
}

func TestEventTransitions(t *testing.T) {
	now := time.Now().UTC()
	item := &Event{Status: StatusPending}
	item.MarkAttempt(now)
	if item.Attempts != 1 || item.Status != StatusDelivering {
		t.Fatalf("after attempt: %+v", item)
	}

	retryAt := now.Add(time.Second)
	item.MarkRetry(errors.New("temporary"), retryAt, now)
	if item.Status != StatusPending || item.LastError != "temporary" || !item.NextAttemptAt.Equal(retryAt) {
		t.Fatalf("after retry: %+v", item)
	}

	item.MarkDelivered(now)
	if item.Status != StatusDelivered || item.LastError != "" || !item.NextAttemptAt.IsZero() {
		t.Fatalf("after delivered: %+v", item)
	}
}
