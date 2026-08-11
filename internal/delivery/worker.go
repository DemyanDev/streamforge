package delivery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/DemyanDev/streamforge/internal/event"
	"github.com/DemyanDev/streamforge/internal/queue"
	"github.com/DemyanDev/streamforge/internal/signing"
)

const maxResponseBodyBytes = 4 << 10

type EventQueue interface {
	Enqueue(context.Context, *event.Event) error
	Dequeue(context.Context) (*event.Event, error)
}

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type RequestSigner interface {
	Sign(eventID string, payload []byte, timestamp time.Time) (signing.Headers, error)
}

type WorkerConfig struct {
	Concurrency    int
	RequestTimeout time.Duration
	MaxAttempts    int
	BaseBackoff    time.Duration
	Signer         RequestSigner
}

type Worker struct {
	queue  EventQueue
	client HTTPDoer
	cfg    WorkerConfig
	logger *slog.Logger
	now    func() time.Time
	wait   func(context.Context, time.Duration) error
}

func NewWorker(events EventQueue, cfg WorkerConfig, logger *slog.Logger) *Worker {
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 1
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 10 * time.Second
	}
	if cfg.MaxAttempts < 1 {
		cfg.MaxAttempts = 1
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = 250 * time.Millisecond
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Worker{
		queue:  events,
		client: &http.Client{Timeout: cfg.RequestTimeout},
		cfg:    cfg,
		logger: logger,
		now:    time.Now,
		wait:   waitContext,
	}
}

func (w *Worker) Run(ctx context.Context) error {
	if w.queue == nil {
		return errors.New("delivery queue is nil")
	}

	var group sync.WaitGroup
	group.Add(w.cfg.Concurrency)
	for workerID := 0; workerID < w.cfg.Concurrency; workerID++ {
		go func(id int) {
			defer group.Done()
			w.runOne(ctx, id)
		}(workerID)
	}
	group.Wait()
	return ctx.Err()
}

func (w *Worker) runOne(ctx context.Context, workerID int) {
	logger := w.logger.With("worker_id", workerID)
	for {
		item, err := w.queue.Dequeue(ctx)
		if err != nil {
			if !errors.Is(err, context.Canceled) && !errors.Is(err, queue.ErrClosed) {
				logger.Error("dequeue event", "error", err)
			}
			return
		}
		if err := w.deliverWithRetry(ctx, item); err != nil {
			logger.Error("event delivery exhausted", "event_id", item.ID, "error", err)
		} else {
			logger.Info("event delivered", "event_id", item.ID, "attempts", item.Attempts)
		}
	}
}

func (w *Worker) deliverWithRetry(ctx context.Context, item *event.Event) error {
	if item == nil {
		return errors.New("event is nil")
	}

	var lastErr error
	for item.Attempts < w.cfg.MaxAttempts {
		now := w.now().UTC()
		item.MarkAttempt(now)
		lastErr = w.deliverOnce(ctx, item)
		if lastErr == nil {
			item.MarkDelivered(w.now().UTC())
			return nil
		}

		if item.Attempts >= w.cfg.MaxAttempts || !retryable(lastErr) {
			item.MarkFailed(lastErr, w.now().UTC())
			return lastErr
		}

		delay := exponentialBackoff(w.cfg.BaseBackoff, item.Attempts)
		next := w.now().UTC().Add(delay)
		item.MarkRetry(lastErr, next, w.now().UTC())
		if err := w.wait(ctx, delay); err != nil {
			item.MarkFailed(err, w.now().UTC())
			return err
		}
	}
	return lastErr
}

func (w *Worker) deliverOnce(ctx context.Context, item *event.Event) error {
	requestCtx, cancel := context.WithTimeout(ctx, w.cfg.RequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, item.Endpoint, bytes.NewReader(item.Payload))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	for key, value := range item.Headers {
		req.Header.Set(key, value)
	}
	if w.cfg.Signer != nil {
		headers, err := w.cfg.Signer.Sign(item.ID, item.Payload, w.now().UTC())
		if err != nil {
			return &signatureError{err: err}
		}
		headers.Apply(req.Header)
	}
	// Protocol headers are written last so tenant input cannot override delivery identity.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "StreamForge/0.1")
	req.Header.Set("X-StreamForge-Event-ID", item.ID)
	req.Header.Set("X-StreamForge-Attempt", strconv.Itoa(item.Attempts))

	resp, err := w.client.Do(req)
	if err != nil {
		return &transportError{err: err}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return &statusError{code: resp.StatusCode, body: string(body)}
}

type transportError struct{ err error }

func (e *transportError) Error() string { return "delivery transport: " + e.err.Error() }
func (e *transportError) Unwrap() error { return e.err }

type signatureError struct{ err error }

func (e *signatureError) Error() string { return "sign delivery request: " + e.err.Error() }
func (e *signatureError) Unwrap() error { return e.err }

type statusError struct {
	code int
	body string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("delivery returned status %d: %s", e.code, e.body)
}

func retryable(err error) bool {
	var status *statusError
	if errors.As(err, &status) {
		return status.code == http.StatusRequestTimeout || status.code == http.StatusTooManyRequests || status.code >= 500
	}
	var transport *transportError
	return errors.As(err, &transport)
}

func exponentialBackoff(base time.Duration, attempt int) time.Duration {
	if attempt <= 1 {
		return base
	}
	shift := attempt - 1
	if shift > 10 {
		shift = 10
	}
	return base * time.Duration(1<<shift)
}

func waitContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
