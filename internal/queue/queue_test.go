package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DemyanDev/streamforge/internal/event"
)

func TestMemoryRoundTrip(t *testing.T) {
	q := NewMemory(2)
	want := &event.Event{ID: "event-1"}
	if err := q.Enqueue(context.Background(), want); err != nil {
		t.Fatalf("Enqueue() error = %v", err)
	}
	if q.Len() != 1 {
		t.Fatalf("Len() = %d", q.Len())
	}
	got, err := q.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Dequeue() error = %v", err)
	}
	if got != want {
		t.Fatalf("Dequeue() = %p, want %p", got, want)
	}
}

func TestMemoryRejectsNil(t *testing.T) {
	q := NewMemory(1)
	if err := q.Enqueue(context.Background(), nil); !errors.Is(err, ErrNilEvent) {
		t.Fatalf("Enqueue(nil) error = %v", err)
	}
}

func TestMemoryEnqueueHonorsContextWhenFull(t *testing.T) {
	q := NewMemory(1)
	if err := q.Enqueue(context.Background(), &event.Event{ID: "first"}); err != nil {
		t.Fatalf("first Enqueue() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := q.Enqueue(ctx, &event.Event{ID: "second"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Enqueue() error = %v", err)
	}
}

func TestMemoryDequeueHonorsContextWhenEmpty(t *testing.T) {
	q := NewMemory(1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := q.Dequeue(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Dequeue() error = %v", err)
	}
}

func TestMemoryCloseIsIdempotent(t *testing.T) {
	q := NewMemory(1)
	q.Close()
	q.Close()
	if err := q.Enqueue(context.Background(), &event.Event{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Enqueue() after Close error = %v", err)
	}
	if _, err := q.Dequeue(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("Dequeue() after Close error = %v", err)
	}
}

func TestMemoryCloseUnblocksBlockedEnqueue(t *testing.T) {
	q := NewMemory(1)
	if err := q.Enqueue(context.Background(), &event.Event{ID: "first"}); err != nil {
		t.Fatalf("first Enqueue() error = %v", err)
	}

	result := make(chan error, 1)
	go func() {
		result <- q.Enqueue(context.Background(), &event.Event{ID: "blocked"})
	}()

	q.Close()
	select {
	case err := <-result:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("blocked Enqueue() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock Enqueue")
	}
}

func TestNewMemoryNormalizesInvalidCapacity(t *testing.T) {
	q := NewMemory(0)
	if q.Cap() != 1 {
		t.Fatalf("Cap() = %d", q.Cap())
	}
}
