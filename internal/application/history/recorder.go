// Package history provides application services for state history recording and retention.
package history

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	domhistory "github.com/domus-hub/domus/internal/domain/history"
)

// RecorderConfig tunes the batching and flush behavior of the state recorder.
type RecorderConfig struct {
	BatchSize     int
	FlushInterval time.Duration
}

// Recorder batches entity state changes and commits them asynchronously to SQLite.
type Recorder struct {
	repo        domhistory.Repository
	bus         events.Bus
	cfg         RecorderConfig
	queue       chan *domhistory.StateHistory
	stopCh      chan struct{}
	doneCh      chan struct{}
	unsubscribe func()
	mu          sync.Mutex
	running     bool
	pending     []*domhistory.StateHistory
	stopErr     error
}

// NewRecorder constructs a new batched state history Recorder.
func NewRecorder(repo domhistory.Repository, bus events.Bus, cfg RecorderConfig) *Recorder {
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 50
	}
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = 2 * time.Second
	}

	return &Recorder{
		repo:   repo,
		bus:    bus,
		cfg:    cfg,
		queue:  make(chan *domhistory.StateHistory, 1000),
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
}

// Start begins listening to domain events and flushes state entries in batches.
func (r *Recorder) Start(ctx context.Context) error {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return nil
	}
	r.running = true
	r.mu.Unlock()

	if r.bus != nil {
		r.unsubscribe = r.bus.Subscribe(events.EntityStateChanged, func(c context.Context, e events.Event) error {
			r.handleStateChangedEvent(e)
			return nil
		})
	}

	go r.runLoop()
	return nil
}

// RecordState enqueues an explicit state snapshot.
func (r *Recorder) RecordState(entityID, state string, at time.Time) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	entry := &domhistory.StateHistory{
		EntityID:   entityID,
		State:      state,
		RecordedAt: at,
	}

	select {
	case r.queue <- entry:
	default:
		slog.Warn("state history queue is full, dropping entry", "entity_id", entityID)
	}
}

func (r *Recorder) handleStateChangedEvent(e events.Event) {
	payload, ok := e.Payload.(map[string]any)
	if !ok {
		return
	}

	var entityID string
	if id, ok := payload["entity_id"].(string); ok && id != "" {
		entityID = id
	} else if key, ok := payload["entity_key"].(string); ok && key != "" {
		entityID = key
	}

	if entityID == "" {
		return
	}

	var stateStr string
	if s, ok := payload["state"].(string); ok {
		stateStr = s
	} else if payload["state"] != nil {
		if b, err := json.Marshal(payload["state"]); err == nil {
			stateStr = string(b)
		}
	}
	if stateStr == "" {
		stateStr = "null"
	}

	r.RecordState(entityID, stateStr, e.OccurredAt)
}

func (r *Recorder) runLoop() {
	defer close(r.doneCh)
	ticker := time.NewTicker(r.cfg.FlushInterval)
	defer ticker.Stop()

	const (
		initialRetryDelay = 100 * time.Millisecond
		maxRetryDelay     = 5 * time.Second
		shutdownFlushTTL  = 15 * time.Second
	)

	var batch []*domhistory.StateHistory
	retryDelay := initialRetryDelay
	var retryAt time.Time
	var fatalErr error
	stopping := false
	var stopDeadline time.Time

	flush := func() bool {
		if len(batch) == 0 || fatalErr != nil {
			return len(batch) == 0
		}
		if !retryAt.IsZero() && time.Now().Before(retryAt) {
			return false
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := r.repo.SaveBatch(ctx, batch)
		cancel()
		if err != nil {
			if errors.Is(err, domhistory.ErrBatchCommitOutcomeUnknown) {
				fatalErr = fmt.Errorf("history batch was not retried because commit outcome is unknown: %w", err)
				slog.Error("history batch commit outcome is unknown; retaining batch to avoid duplicates",
					"count", len(batch), "error", err)
				return false
			}

			slog.Error("failed to flush state history batch; retaining for retry",
				"count", len(batch), "retry_in", retryDelay, "error", err)
			retryAt = time.Now().Add(retryDelay)
			if retryDelay < maxRetryDelay {
				retryDelay *= 2
				if retryDelay > maxRetryDelay {
					retryDelay = maxRetryDelay
				}
			}
			return false
		}

		batch = nil
		retryAt = time.Time{}
		retryDelay = initialRetryDelay
		return true
	}

	retainPending := func() {
		if len(batch) == 0 {
			return
		}
		copyOfBatch := make([]*domhistory.StateHistory, len(batch))
		copy(copyOfBatch, batch)
		r.mu.Lock()
		r.pending = append(r.pending, copyOfBatch...)
		if fatalErr != nil {
			r.stopErr = fmt.Errorf("state history shutdown left %d unpersisted entries: %w", len(copyOfBatch), fatalErr)
		} else {
			r.stopErr = fmt.Errorf("state history shutdown left %d unpersisted entries after retry deadline", len(copyOfBatch))
		}
		r.mu.Unlock()
		slog.Error("state history entries remain pending after shutdown",
			"count", len(copyOfBatch), "error", r.stopErr)
		batch = nil
	}

	for {
		if stopping {
			// Drain anything already queued before the final persistence attempts.
			for {
				select {
				case entry := <-r.queue:
					batch = append(batch, entry)
				default:
					goto drained
				}
			}
		drained:
			if len(batch) == 0 {
				return
			}
			if fatalErr != nil || !time.Now().Before(stopDeadline) {
				retainPending()
				return
			}
			if flush() {
				continue
			}

			wait := time.Until(stopDeadline)
			if !retryAt.IsZero() && time.Until(retryAt) < wait {
				wait = time.Until(retryAt)
			}
			if wait <= 0 {
				continue
			}
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case entry := <-r.queue:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				batch = append(batch, entry)
			}
			continue
		}

		select {
		case entry := <-r.queue:
			batch = append(batch, entry)
			if len(batch) >= r.cfg.BatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-r.stopCh:
			stopping = true
			stopDeadline = time.Now().Add(shutdownFlushTTL)
		}
	}
}

// Stop unsubscribes from the event bus, retries transient persistence failures,
// and logs if entries could not safely be committed during shutdown.
func (r *Recorder) Stop() {
	if err := r.StopWithError(); err != nil {
		slog.Error("state history recorder stopped with pending entries", "error", err, "pending", r.PendingCount())
	}
}

// StopWithError performs the recorder shutdown and returns an error if entries
// could not safely be committed. Stop remains void for API compatibility.
func (r *Recorder) StopWithError() error {
	r.mu.Lock()
	if !r.running {
		err := r.stopErr
		r.mu.Unlock()
		return err
	}
	r.running = false
	r.mu.Unlock()

	if r.unsubscribe != nil {
		r.unsubscribe()
		r.unsubscribe = nil
	}

	close(r.stopCh)
	<-r.doneCh

	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopErr
}

// PendingCount reports entries retained in memory after a failed shutdown flush.
// An unknown commit outcome is not retried automatically to avoid duplicate rows.
func (r *Recorder) PendingCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pending)
}
