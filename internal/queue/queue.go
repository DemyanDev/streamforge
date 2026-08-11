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
	items chan *event.Event
	done  chan struct{}
	once  sync.Once
}

func NewMemory(capacity int) *Memory {
	if capacity < 1 {
		capacity = 1
	}
	return &Memory{
		items: make(chan *event.Event, capacity),
		done:  make(chan struct{}),
	}
}

func (q *Memory) Enqueue(ctx context.Context, item *event.Event) error {
	if item == nil {
		return ErrNilEvent
	}

	select {
	case <-q.done:
		return ErrClosed
	default:
	}

	select {
	case q.items <- item:
		return nil
	case <-q.done:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *Memory) Dequeue(ctx context.Context) (*event.Event, error) {
	select {
	case item := <-q.items:
		return item, nil
	case <-q.done:
		return nil, ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (q *Memory) Close() {
	q.once.Do(func() {
		close(q.done)
	})
}

func (q *Memory) Len() int {
	return len(q.items)
}

func (q *Memory) Cap() int {
	return cap(q.items)
}
