package queue

import (
	"context"
	"errors"
	"sync"

	"github.com/DemyanDev/streamforge/internal/event"
)

var (
	ErrClosed   = errors.New("queue is closed")
	ErrNilEvent = errors.New("event must not be nil")
)

type Queue interface {
	Enqueue(context.Context, *event.Event) error
	Dequeue(context.Context) (*event.Event, error)
}

type Memory struct {
	items  chan *event.Event
	mu     sync.RWMutex
	closed bool
	once   sync.Once
}

func NewMemory(capacity int) *Memory {
	if capacity < 1 {
		capacity = 1
	}
	return &Memory{items: make(chan *event.Event, capacity)}
}

func (q *Memory) Enqueue(ctx context.Context, item *event.Event) error {
	if item == nil {
		return ErrNilEvent
	}

	// The read lock intentionally spans the send. Close takes the write lock,
	// so the channel cannot be closed between the state check and the send.
	q.mu.RLock()
	defer q.mu.RUnlock()
	if q.closed {
		return ErrClosed
	}

	select {
	case q.items <- item:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *Memory) Dequeue(ctx context.Context) (*event.Event, error) {
	select {
	case item, ok := <-q.items:
		if !ok {
			return nil, ErrClosed
		}
		return item, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (q *Memory) Close() {
	q.once.Do(func() {
		q.mu.Lock()
		q.closed = true
		close(q.items)
		q.mu.Unlock()
	})
}

func (q *Memory) Len() int {
	return len(q.items)
}

func (q *Memory) Cap() int {
	return cap(q.items)
}
