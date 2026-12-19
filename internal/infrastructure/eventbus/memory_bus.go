// Package eventbus implements an in-memory, bounded, concurrent event bus
// fulfilling the domain events.Bus interface with dedicated queues and timeout protection.
package eventbus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
)

// ErrBusClosed is returned when publishing to an already closed bus.
var ErrBusClosed = errors.New("eventbus: bus is closed")

// ErrQueueFull is returned when the internal event buffer has reached capacity.
var ErrQueueFull = errors.New("eventbus: queue is full")

// Config defines the operational parameters for MemoryBus.
type Config struct {
	// BufferSize is the capacity of the primary event queue.
	BufferSize int
	// Workers is the number of background worker goroutines consuming the primary queue.
	Workers int
	// HandlerTimeout is the maximum duration allocated to each handler execution before timing out.
	// Defaults to 3 seconds if not set.
	HandlerTimeout time.Duration
	// AsyncBufferSize is the capacity of the separate async handler queue.
	// Defaults to 1024 if not set.
	AsyncBufferSize int
	// AsyncWorkers is the number of background workers consuming the async queue.
	// Defaults to 4 if not set.
	AsyncWorkers int
	// PublishTimeout bounds how long Publish waits for queue space before
	// giving up with ErrQueueFull (backpressure). Zero (default) keeps the
	// historical non-blocking behaviour; callers that cannot afford to lose
	// an event should set a timeout and still handle the error.
	PublishTimeout time.Duration
	// DeadLetterSize bounds the in-memory dead-letter ring that records
	// dropped events (queue full, async queue full, handler slot exhausted,
	// bus closed). Defaults to 128. It is a diagnostic aid, not persistence:
	// a crash still loses queued events.
	DeadLetterSize int
	// MaxConcurrentHandlers bounds handler goroutines, including ones that
	// ignore their context after a timeout. When the bound is reached the
	// handler invocation is dropped, counted and dead-lettered instead of
	// leaking another goroutine. Defaults to 64.
	MaxConcurrentHandlers int
}

// Metrics is a point-in-time snapshot of bus counters. Drops are never
// silent: every dropped event increments a counter, is logged, lands in the
// dead-letter ring and (for Publish) is returned as an error to the caller.
type Metrics struct {
	Published           uint64 `json:"published"`
	Delivered           uint64 `json:"delivered"` // handler invocations completed (incl. error/panic)
	DroppedQueueFull    uint64 `json:"dropped_queue_full"`
	DroppedAsyncFull    uint64 `json:"dropped_async_full"`
	DroppedClosed       uint64 `json:"dropped_closed"`
	DroppedHandlerSlots uint64 `json:"dropped_handler_slots"`
	HandlerErrors       uint64 `json:"handler_errors"`
	HandlerPanics       uint64 `json:"handler_panics"`
	HandlerTimeouts     uint64 `json:"handler_timeouts"`
	QueueDepth          int    `json:"queue_depth"`
	AsyncQueueDepth     int    `json:"async_queue_depth"`
	DeadLetters         int    `json:"dead_letters"`
}

// DeadLetter records one dropped event for diagnostics.
type DeadLetter struct {
	Event     events.Event `json:"event"`
	Reason    string       `json:"reason"`
	DroppedAt time.Time    `json:"dropped_at"`
}

type subscriberEntry struct {
	id      uint64
	handler events.Handler
	isAsync bool
}

type asyncJob struct {
	ctx     context.Context
	handler events.Handler
	event   events.Event
}

// MemoryBus is a thread-safe, bounded, in-memory implementation of events.Bus.
// It features separate queues for core events and asynchronous I/O-bound handlers,
// as well as per-handler execution timeouts to protect the core hub from lagging subscribers.
type MemoryBus struct {
	cfg Config

	mu sync.RWMutex
	// sendMu serializes queue sends against Close so no sender can race a channel close.
	sendMu    sync.RWMutex
	specific  map[events.EventType]map[uint64]subscriberEntry
	wildcards map[uint64]subscriberEntry
	nextSubID atomic.Uint64

	queue      chan events.Event
	asyncQueue chan asyncJob
	done       chan struct{}
	closed     atomic.Bool
	wg         sync.WaitGroup

	handlerSlots chan struct{}

	published           atomic.Uint64
	delivered           atomic.Uint64
	droppedQueueFull    atomic.Uint64
	droppedAsyncFull    atomic.Uint64
	droppedClosed       atomic.Uint64
	droppedHandlerSlots atomic.Uint64
	handlerErrors       atomic.Uint64
	handlerPanics       atomic.Uint64
	handlerTimeouts     atomic.Uint64

	dlMu        sync.Mutex
	deadLetters []DeadLetter
}

// NewMemoryBus constructs and starts a new MemoryBus instance.
func NewMemoryBus(cfg Config) *MemoryBus {
	if cfg.BufferSize <= 0 {
		cfg.BufferSize = 1024
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 4
	}
	if cfg.HandlerTimeout <= 0 {
		cfg.HandlerTimeout = 3 * time.Second
	}
	if cfg.AsyncBufferSize <= 0 {
		cfg.AsyncBufferSize = 1024
	}
	if cfg.AsyncWorkers <= 0 {
		cfg.AsyncWorkers = 4
	}
	if cfg.DeadLetterSize <= 0 {
		cfg.DeadLetterSize = 128
	}
	if cfg.MaxConcurrentHandlers <= 0 {
		cfg.MaxConcurrentHandlers = 64
	}

	b := &MemoryBus{
		cfg:          cfg,
		specific:     make(map[events.EventType]map[uint64]subscriberEntry),
		wildcards:    make(map[uint64]subscriberEntry),
		queue:        make(chan events.Event, cfg.BufferSize),
		asyncQueue:   make(chan asyncJob, cfg.AsyncBufferSize),
		done:         make(chan struct{}),
		handlerSlots: make(chan struct{}, cfg.MaxConcurrentHandlers),
	}

	// Start core dispatcher workers
	for i := 0; i < cfg.Workers; i++ {
		b.wg.Add(1)
		go b.coreWorker()
	}

	// Start dedicated async handler workers
	for i := 0; i < cfg.AsyncWorkers; i++ {
		b.wg.Add(1)
		go b.asyncWorker()
	}

	return b
}

// Publish enqueues an event for asynchronous delivery to matching subscribers.
// Returns an error if the bus is closed, context is canceled, or queue is full.
func (b *MemoryBus) Publish(ctx context.Context, event events.Event) error {
	b.sendMu.RLock()
	defer b.sendMu.RUnlock()
	if b.closed.Load() {
		b.droppedClosed.Add(1)
		b.recordDeadLetter(event, "bus_closed")
		return ErrBusClosed
	}

	if event.TraceParent == "" {
		if tc := events.TraceFromContext(ctx); tc != nil {
			event.TraceParent = tc.String()
		}
	}

	if b.cfg.PublishTimeout > 0 {
		timer := time.NewTimer(b.cfg.PublishTimeout)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case b.queue <- event:
			b.published.Add(1)
			return nil
		case <-timer.C:
		}
	} else {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case b.queue <- event:
			b.published.Add(1)
			return nil
		default:
		}
	}
	b.droppedQueueFull.Add(1)
	b.recordDeadLetter(event, "queue_full")
	slog.Warn("eventbus: queue full, event dropped (counted and dead-lettered)",
		"event_id", event.ID, "event_type", string(event.Type),
		"dropped_total", b.droppedQueueFull.Load())
	return ErrQueueFull
}

// Metrics returns a snapshot of the bus counters.
func (b *MemoryBus) Metrics() Metrics {
	b.dlMu.Lock()
	dl := len(b.deadLetters)
	b.dlMu.Unlock()
	return Metrics{
		Published:           b.published.Load(),
		Delivered:           b.delivered.Load(),
		DroppedQueueFull:    b.droppedQueueFull.Load(),
		DroppedAsyncFull:    b.droppedAsyncFull.Load(),
		DroppedClosed:       b.droppedClosed.Load(),
		DroppedHandlerSlots: b.droppedHandlerSlots.Load(),
		HandlerErrors:       b.handlerErrors.Load(),
		HandlerPanics:       b.handlerPanics.Load(),
		HandlerTimeouts:     b.handlerTimeouts.Load(),
		QueueDepth:          len(b.queue),
		AsyncQueueDepth:     len(b.asyncQueue),
		DeadLetters:         dl,
	}
}

// DeadLetters returns a copy of the bounded dead-letter ring, oldest first.
func (b *MemoryBus) DeadLetters() []DeadLetter {
	b.dlMu.Lock()
	defer b.dlMu.Unlock()
	return append([]DeadLetter(nil), b.deadLetters...)
}

func (b *MemoryBus) recordDeadLetter(evt events.Event, reason string) {
	b.dlMu.Lock()
	defer b.dlMu.Unlock()
	b.deadLetters = append(b.deadLetters, DeadLetter{Event: evt, Reason: reason, DroppedAt: time.Now().UTC()})
	if excess := len(b.deadLetters) - b.cfg.DeadLetterSize; excess > 0 {
		b.deadLetters = append([]DeadLetter(nil), b.deadLetters[excess:]...)
	}
}

// Subscribe registers a standard core handler for a specific event type.
// Returns an idempotent unsubscribe function.
func (b *MemoryBus) Subscribe(eventType events.EventType, handler events.Handler) func() {
	return b.registerSubscriber(eventType, handler, false)
}

// SubscribeAsync registers an asynchronous handler for a specific event type.
// Async handlers are dispatched to a separate queue with an independent worker pool,
// ensuring slow operations (e.g. external network I/O, webhooks, push notifications) never block the core loop.
func (b *MemoryBus) SubscribeAsync(eventType events.EventType, handler events.Handler) func() {
	return b.registerSubscriber(eventType, handler, true)
}

// SubscribeAll registers a handler for all event types.
// Returns an idempotent unsubscribe function.
func (b *MemoryBus) SubscribeAll(handler events.Handler) func() {
	return b.registerWildcard(handler, false)
}

// SubscribeAllAsync registers an asynchronous wildcard handler for all event types.
func (b *MemoryBus) SubscribeAllAsync(handler events.Handler) func() {
	return b.registerWildcard(handler, true)
}

func (b *MemoryBus) registerSubscriber(eventType events.EventType, handler events.Handler, isAsync bool) func() {
	id := b.nextSubID.Add(1)

	b.mu.Lock()
	if b.specific[eventType] == nil {
		b.specific[eventType] = make(map[uint64]subscriberEntry)
	}
	b.specific[eventType][id] = subscriberEntry{id: id, handler: handler, isAsync: isAsync}
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.specific[eventType], id)
			if len(b.specific[eventType]) == 0 {
				delete(b.specific, eventType)
			}
			b.mu.Unlock()
		})
	}
}

func (b *MemoryBus) registerWildcard(handler events.Handler, isAsync bool) func() {
	id := b.nextSubID.Add(1)

	b.mu.Lock()
	b.wildcards[id] = subscriberEntry{id: id, handler: handler, isAsync: isAsync}
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.wildcards, id)
			b.mu.Unlock()
		})
	}
}

// Close stops the bus, closes all internal queues, and waits for worker goroutines to complete.
func (b *MemoryBus) Close() error {
	b.sendMu.Lock()
	if b.closed.CompareAndSwap(false, true) {
		close(b.done)
		close(b.queue)
		close(b.asyncQueue)
	}
	b.sendMu.Unlock()

	b.wg.Wait()
	return nil
}

func (b *MemoryBus) coreWorker() {
	defer b.wg.Done()

	for evt := range b.queue {
		b.dispatch(evt)
	}
}

func (b *MemoryBus) asyncWorker() {
	defer b.wg.Done()

	for job := range b.asyncQueue {
		b.invokeHandlerWithTimeout(job.ctx, job.handler, job.event)
	}
}

func (b *MemoryBus) dispatch(evt events.Event) {
	b.mu.RLock()
	coreHandlers := make([]events.Handler, 0, len(b.wildcards)+len(b.specific[evt.Type]))
	asyncHandlers := make([]events.Handler, 0, len(b.wildcards)+len(b.specific[evt.Type]))

	for _, sub := range b.wildcards {
		if sub.isAsync {
			asyncHandlers = append(asyncHandlers, sub.handler)
		} else {
			coreHandlers = append(coreHandlers, sub.handler)
		}
	}
	for _, sub := range b.specific[evt.Type] {
		if sub.isAsync {
			asyncHandlers = append(asyncHandlers, sub.handler)
		} else {
			coreHandlers = append(coreHandlers, sub.handler)
		}
	}
	b.mu.RUnlock()

	ctx := context.Background()
	if evt.TraceParent != "" {
		if tc, err := events.ParseTraceParent(evt.TraceParent); err == nil {
			ctx = events.ContextWithTrace(ctx, tc)
		}
	}

	// 1. Offload async handlers immediately to separate asyncQueue without blocking core
	for _, handler := range asyncHandlers {
		job := asyncJob{
			ctx:     ctx,
			handler: handler,
			event:   evt,
		}

		// Close must not close asyncQueue while a dispatcher is sending to it.
		b.sendMu.RLock()
		if b.closed.Load() {
			// Shutdown must not abandon the core handlers below: only the
			// async offload is skipped, and it is counted + dead-lettered.
			b.droppedAsyncFull.Add(1)
			b.recordDeadLetter(evt, "async_skipped_bus_closed")
			b.sendMu.RUnlock()
			continue
		}
		select {
		case b.asyncQueue <- job:
		default:
			b.droppedAsyncFull.Add(1)
			b.recordDeadLetter(evt, "async_queue_full")
			slog.Warn("eventbus: async queue full, dropping async event handler (counted and dead-lettered)",
				"event_id", evt.ID,
				"event_type", string(evt.Type),
				"dropped_total", b.droppedAsyncFull.Load(),
			)
		}
		b.sendMu.RUnlock()
	}

	// 2. Execute core handlers with strict timeout protection
	for _, handler := range coreHandlers {
		b.invokeHandlerWithTimeout(ctx, handler, evt)
	}
}

func (b *MemoryBus) invokeHandlerWithTimeout(ctx context.Context, handler events.Handler, evt events.Event) {
	// Bound handler goroutines: a handler that ignores its context after a
	// timeout keeps its slot until it actually returns, so timed-out
	// handlers cannot leak without limit. Exhaustion drops (counted +
	// dead-lettered) instead of spawning.
	select {
	case b.handlerSlots <- struct{}{}:
	default:
		b.droppedHandlerSlots.Add(1)
		b.recordDeadLetter(evt, "handler_slots_exhausted")
		slog.Error("eventbus: handler slots exhausted, invocation dropped (counted and dead-lettered)",
			"event_id", evt.ID, "event_type", string(evt.Type),
			"max_concurrent_handlers", b.cfg.MaxConcurrentHandlers)
		return
	}

	hCtx, cancel := context.WithTimeout(ctx, b.cfg.HandlerTimeout)
	defer cancel()

	done := make(chan struct{})
	var handlerErr error
	var panicked any

	go func() {
		defer func() { <-b.handlerSlots }()
		defer func() {
			if r := recover(); r != nil {
				panicked = r
			}
			close(done)
		}()
		handlerErr = handler(hCtx, evt)
	}()

	select {
	case <-done:
		b.delivered.Add(1)
		if panicked != nil {
			b.handlerPanics.Add(1)
			slog.Error("eventbus: panic recovered in event handler",
				"event_id", evt.ID,
				"event_type", string(evt.Type),
				"panic", fmt.Sprintf("%v", panicked),
			)
		} else if handlerErr != nil {
			b.handlerErrors.Add(1)
			slog.Warn("eventbus: handler returned error",
				"event_id", evt.ID,
				"event_type", string(evt.Type),
				"error", handlerErr,
			)
		}
	case <-hCtx.Done():
		b.handlerTimeouts.Add(1)
		slog.Error("eventbus: handler execution timed out, unblocking dispatcher worker (goroutine keeps its bounded slot until it returns)",
			"event_id", evt.ID,
			"event_type", string(evt.Type),
			"timeout", b.cfg.HandlerTimeout.String(),
		)
	}
}
