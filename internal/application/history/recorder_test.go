package history_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	apphistory "github.com/domus-hub/domus/internal/application/history"
	domhistory "github.com/domus-hub/domus/internal/domain/history"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
)

type mockHistoryRepo struct {
	mu      sync.Mutex
	batches           [][]*domhistory.StateHistory
	failures          int
	ambiguousFailures int
}

func (m *mockHistoryRepo) SaveBatch(ctx context.Context, entries []*domhistory.StateHistory) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failures > 0 {
		m.failures--
		return errors.New("temporary database busy")
	}
	if m.ambiguousFailures > 0 {
		m.ambiguousFailures--
		return domhistory.ErrBatchCommitOutcomeUnknown
	}
	copied := make([]*domhistory.StateHistory, len(entries))
	copy(copied, entries)
	m.batches = append(m.batches, copied)
	return nil
}

func (m *mockHistoryRepo) ListByEntity(ctx context.Context, filter domhistory.HistoryFilter) ([]*domhistory.StateHistory, error) {
	return nil, nil
}

func (m *mockHistoryRepo) PurgeOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}

func TestRecorder_BatchedFlush(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 100, Workers: 1})
	defer bus.Close()

	repo := &mockHistoryRepo{}
	recorder := apphistory.NewRecorder(repo, bus, apphistory.RecorderConfig{
		BatchSize:     3,
		FlushInterval: 50 * time.Millisecond,
	})

	if err := recorder.Start(ctx); err != nil {
		t.Fatalf("failed to start recorder: %v", err)
	}
	defer recorder.Stop()

	// Publish 2 events (less than BatchSize)
	state1, _ := json.Marshal("on")
	state2, _ := json.Marshal("off")
	recorder.RecordState("light.salon", string(state1), time.Now())
	recorder.RecordState("light.kitchen", string(state2), time.Now())

	// Give time for interval flush
	time.Sleep(100 * time.Millisecond)

	repo.mu.Lock()
	countBatches := len(repo.batches)
	var totalEntries int
	for _, b := range repo.batches {
		totalEntries += len(b)
	}
	repo.mu.Unlock()

	if countBatches == 0 || totalEntries != 2 {
		t.Fatalf("expected 2 entries flushed via interval, got %d entries in %d batches", totalEntries, countBatches)
	}

	// Publish 3 events rapidly to trigger immediate batch flush
	for i := 0; i < 3; i++ {
		recorder.RecordState("sensor.temp", `{"val":20}`, time.Now())
	}

	// Wait for the worker to persist the batch instead of relying on a
	// scheduler-sensitive fixed sleep. The batch flush is synchronous in the
	// recorder goroutine, but that goroutine may not be scheduled immediately.
	deadline := time.Now().Add(time.Second)
	var totalAfter int
	for time.Now().Before(deadline) {
		repo.mu.Lock()
		totalAfter = 0
		for _, b := range repo.batches {
			totalAfter += len(b)
		}
		repo.mu.Unlock()

		if totalAfter == 5 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if totalAfter != 5 {
		t.Fatalf("expected 5 total entries after batch flush, got %d", totalAfter)
	}
}

func TestRecorder_FlushOnStop(t *testing.T) {
	ctx := context.Background()
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 100, Workers: 1})
	defer bus.Close()

	repo := &mockHistoryRepo{}
	recorder := apphistory.NewRecorder(repo, bus, apphistory.RecorderConfig{
		BatchSize:     100,
		FlushInterval: 10 * time.Second, // Long interval
	})

	if err := recorder.Start(ctx); err != nil {
		t.Fatalf("failed to start recorder: %v", err)
	}

	recorder.RecordState("switch.fan", `"on"`, time.Now())
	recorder.Stop() // Should flush remaining items

	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.batches) != 1 || len(repo.batches[0]) != 1 {
		t.Fatalf("expected 1 entry flushed on stop, got %v", repo.batches)
	}
}

func TestRecorder_RetriesTransientBatchFailure(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 100, Workers: 1})
	defer bus.Close()

	repo := &mockHistoryRepo{failures: 1}
	recorder := apphistory.NewRecorder(repo, bus, apphistory.RecorderConfig{
		BatchSize:     1,
		FlushInterval: 10 * time.Millisecond,
	})
	if err := recorder.Start(context.Background()); err != nil {
		t.Fatalf("failed to start recorder: %v", err)
	}

	recorder.RecordState("sensor.retry", "23.5", time.Now())
	if err := recorder.StopWithError(); err != nil {
		t.Fatalf("Stop should succeed after transient failure is retried: %v", err)
	}

	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.batches) != 1 || len(repo.batches[0]) != 1 {
		t.Fatalf("expected the retained batch to be persisted once after retry, got %d batches", len(repo.batches))
	}
	if recorder.PendingCount() != 0 {
		t.Fatalf("expected no pending entries after successful retry, got %d", recorder.PendingCount())
	}
}

func TestRecorder_DoesNotRetryAmbiguousCommit(t *testing.T) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 100, Workers: 1})
	defer bus.Close()

	repo := &mockHistoryRepo{ambiguousFailures: 1}
	recorder := apphistory.NewRecorder(repo, bus, apphistory.RecorderConfig{
		BatchSize:     1,
		FlushInterval: 10 * time.Millisecond,
	})
	if err := recorder.Start(context.Background()); err != nil {
		t.Fatalf("failed to start recorder: %v", err)
	}

	recorder.RecordState("sensor.ambiguous", "21.0", time.Now())
	err := recorder.StopWithError()
	if err == nil {
		t.Fatal("expected StopWithError to report ambiguous commit")
	}
	if recorder.PendingCount() != 1 {
		t.Fatalf("expected the ambiguous batch to remain pending, got %d", recorder.PendingCount())
	}

	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.batches) != 0 {
		t.Fatalf("ambiguous batch must not be blindly retried, got %d successful writes", len(repo.batches))
	}
}
