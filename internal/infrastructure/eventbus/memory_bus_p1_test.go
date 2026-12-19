package eventbus

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
)

// Regression tests for audit C06: drops must be counted and dead-lettered,
// Publish must offer bounded backpressure, and timed-out handlers must not
// leak goroutines without limit.

func TestMemoryBus_QueueFullCountedAndDeadLettered(t *testing.T) {
	bus := NewMemoryBus(Config{BufferSize: 1, Workers: 1, HandlerTimeout: 5 * time.Second})
	defer bus.Close()
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	bus.Subscribe(events.EntityStateChanged, func(ctx context.Context, e events.Event) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		return nil
	})
	ctx := context.Background()
	if err := bus.Publish(ctx, events.Event{ID: "1", Type: events.EntityStateChanged}); err != nil {
		t.Fatal(err)
	}
	<-started // worker busy
	if err := bus.Publish(ctx, events.Event{ID: "2", Type: events.EntityStateChanged}); err != nil {
		t.Fatal(err)
	}
	// Queue (1) full, worker busy: this drop must be visible everywhere.
	err := bus.Publish(ctx, events.Event{ID: "3", Type: events.EntityStateChanged})
	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}
	m := bus.Metrics()
	if m.DroppedQueueFull != 1 || m.Published != 2 {
		t.Fatalf("metrics = %+v, want published=2 dropped_queue_full=1", m)
	}
	dl := bus.DeadLetters()
	if len(dl) != 1 || dl[0].Event.ID != "3" || dl[0].Reason != "queue_full" {
		t.Fatalf("dead letters = %+v, want event 3 queue_full", dl)
	}
	close(release)
}

func TestMemoryBus_PublishTimeoutBackpressure(t *testing.T) {
	bus := NewMemoryBus(Config{BufferSize: 1, Workers: 1, HandlerTimeout: 5 * time.Second, PublishTimeout: 2 * time.Second})
	defer bus.Close()
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	bus.Subscribe(events.EntityStateChanged, func(ctx context.Context, e events.Event) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		return nil
	})
	ctx := context.Background()
	_ = bus.Publish(ctx, events.Event{ID: "1", Type: events.EntityStateChanged})
	<-started
	_ = bus.Publish(ctx, events.Event{ID: "2", Type: events.EntityStateChanged}) // fills queue
	done := make(chan error, 1)
	go func() { done <- bus.Publish(ctx, events.Event{ID: "3", Type: events.EntityStateChanged}) }()
	select {
	case err := <-done:
		t.Fatalf("publish returned early (%v); backpressure should wait", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release) // worker drains, blocked publish must succeed, not drop
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("blocked publish failed after drain: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked publish never completed")
	}
	if m := bus.Metrics(); m.DroppedQueueFull != 0 {
		t.Fatalf("no drop expected with backpressure, metrics=%+v", m)
	}
}

func TestMemoryBus_HandlerSlotsBoundTimedOutGoroutines(t *testing.T) {
	bus := NewMemoryBus(Config{
		BufferSize: 16, Workers: 4, HandlerTimeout: 30 * time.Millisecond,
		MaxConcurrentHandlers: 1,
	})
	defer bus.Close()
	release := make(chan struct{})
	var calls atomic.Int32
	bus.Subscribe(events.EntityStateChanged, func(ctx context.Context, e events.Event) error {
		calls.Add(1)
		<-release // ignores ctx: keeps its slot after timeout
		return nil
	})
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		_ = bus.Publish(ctx, events.Event{ID: string(rune('a' + i)), Type: events.EntityStateChanged})
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if bus.Metrics().DroppedHandlerSlots >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	m := bus.Metrics()
	if m.DroppedHandlerSlots != 3 {
		t.Fatalf("dropped_handler_slots=%d, want 3 (1 running, 3 dropped) metrics=%+v", m.DroppedHandlerSlots, m)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler spawned %d times, want exactly 1 (bounded)", calls.Load())
	}
	if len(bus.DeadLetters()) != 3 {
		t.Fatalf("dead letters=%d, want 3", len(bus.DeadLetters()))
	}
	close(release)
}

func TestMemoryBus_CloseDrainsQueuedCoreHandlers(t *testing.T) {
	bus := NewMemoryBus(Config{BufferSize: 64, Workers: 2, HandlerTimeout: time.Second})
	var handled atomic.Int32
	bus.Subscribe(events.EntityStateChanged, func(ctx context.Context, e events.Event) error {
		handled.Add(1)
		return nil
	})
	// An async subscriber must not cause core handlers to be abandoned on Close.
	bus.SubscribeAsync(events.EntityStateChanged, func(ctx context.Context, e events.Event) error {
		time.Sleep(50 * time.Millisecond)
		return nil
	})
	for i := 0; i < 20; i++ {
		_ = bus.Publish(context.Background(), events.Event{ID: "x", Type: events.EntityStateChanged})
	}
	_ = bus.Close()
	if handled.Load() != 20 {
		t.Fatalf("core handled=%d after Close, want 20 (no abandonment)", handled.Load())
	}
	if err := bus.Publish(context.Background(), events.Event{ID: "late", Type: events.EntityStateChanged}); !errors.Is(err, ErrBusClosed) {
		t.Fatalf("publish after close = %v, want ErrBusClosed", err)
	}
	if bus.Metrics().DroppedClosed != 1 {
		t.Fatalf("dropped_closed not counted: %+v", bus.Metrics())
	}
}
