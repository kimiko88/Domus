// Package chore provides application-level services and workers for managing domestic chores and deadline reminders.
package chore

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/domain/user"
	"sort"
	"github.com/google/uuid"
)

// Service provides use cases for domestic chores.
type Service struct {
	repo domainchore.Repository
	bus  events.Bus
	family user.UserRepository
}

// NewService creates a new chores application service.
func NewService(repo domainchore.Repository, bus events.Bus) *Service {
	return &Service{
		repo: repo,
		bus:  bus,
	}
}

// WithFamilyMembers enables automatic assignment from enabled, non-expired family accounts.
func (s *Service) WithFamilyMembers(repo user.UserRepository) *Service {
    s.family = repo
    return s
}

// choreAssignmentWeight ranks active work by urgency and overdue state.
// Medium is the default for legacy chores without an explicit priority.
func choreAssignmentWeight(item *domainchore.Chore) float64 {
	weight := 2.0
	switch item.Priority {
	case domainchore.PriorityLow:
		weight = 1
	case domainchore.PriorityMedium:
		weight = 2
	case domainchore.PriorityHigh:
		weight = 3
	case domainchore.PriorityUrgent:
		weight = 4
	}
	if item.Status == domainchore.StatusOverdue {
		weight *= 1.5
	}
	return weight
}

// RotateAssignment picks the least-loaded eligible member, breaking ties by
// oldest known chore assignment and then stable user ID. It never trusts a
// client-supplied member list and never assigns to disabled/expired accounts.
func (s *Service) RotateAssignment(ctx context.Context, choreID string) (*domainchore.Chore, error) {
    if s.family == nil { return nil, errors.New("chore: family member repository is unavailable") }
    task, err := s.repo.GetByID(ctx, choreID)
    if err != nil { return nil, err }
    members, err := s.family.List(ctx)
    if err != nil { return nil, err }
    eligible := make([]*user.User, 0, len(members))
    for _, member := range members {
        if member != nil && member.Enabled && !member.IsGuest && member.Role != user.RoleGuest && !member.IsGuestExpired() && member.ID != "" {
            eligible = append(eligible, member)
        }
    }
    if len(eligible) == 0 { return nil, errors.New("chore: no eligible family members for assignment") }
    chores, err := s.repo.List(ctx, domainchore.Filter{})
    if err != nil { return nil, err }
    activeLoad := make(map[string]float64, len(eligible))
    lastAssigned := make(map[string]time.Time, len(eligible))
    for _, item := range chores {
        if item == nil || item.AssignedUserID == "" || item.ID == task.ID { continue }
        if item.Status == domainchore.StatusPending || item.Status == domainchore.StatusOverdue {
            activeLoad[item.AssignedUserID] += choreAssignmentWeight(item)
        }
        if item.CreatedAt.After(lastAssigned[item.AssignedUserID]) {
            lastAssigned[item.AssignedUserID] = item.CreatedAt
        }
    }
    sort.Slice(eligible, func(i, j int) bool {
        a, b := eligible[i], eligible[j]
        if activeLoad[a.ID] != activeLoad[b.ID] { return activeLoad[a.ID] < activeLoad[b.ID] }
        if !lastAssigned[a.ID].Equal(lastAssigned[b.ID]) { return lastAssigned[a.ID].Before(lastAssigned[b.ID]) }
        if (a.ID == task.AssignedUserID) != (b.ID == task.AssignedUserID) { return b.ID == task.AssignedUserID }
        return a.ID < b.ID
    })
    previous := task.AssignedUserID
    task.AssignedUserID = eligible[0].ID
    if err := s.repo.Update(ctx, task); err != nil { return nil, err }
    if s.bus != nil && previous != task.AssignedUserID {
        _ = s.bus.Publish(ctx, events.Event{ID: uuid.NewString(), Type: events.NotificationCreated, OccurredAt: time.Now().UTC(), Source:"domus.chores", Payload:map[string]any{
            "title":"Nuova faccenda assegnata", "message":task.Title, "type":"info", "chore_id":task.ID,
            "user_id":task.AssignedUserID, "broadcast_family":false,
        }})
    }
    return task, nil
}

// CreateTask registers a new domestic chore.
func (s *Service) CreateTask(ctx context.Context, c *domainchore.Chore) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return err
	}

	if s.bus != nil {
		targetUser := c.AssignedUserID
		broadcast := false
		title := "Nuova Faccenda Assegnata: " + c.Title
		msg := c.Description
		if targetUser == "" {
			broadcast = true
			title = "Nuova Faccenda Familiare: " + c.Title
			if msg == "" {
				msg = "Faccenda aperta a tutta la famiglia"
			}
		}
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.NotificationCreated,
			OccurredAt: time.Now().UTC(),
			Source:     "domus.chores",
			Payload: map[string]any{
				"title":            title,
				"message":          msg,
				"type":             "info",
				"chore_id":         c.ID,
				"user_id":          targetUser,
				"broadcast_family": broadcast,
			},
		})
	}

	return nil
}

// CompleteTask marks a chore completed and provisions the next occurrence if recurring.
func (s *Service) CompleteTask(ctx context.Context, id string, completedBy string) error {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if c.Status == domainchore.StatusCompleted {
		return nil
	}

	now := time.Now().UTC()
	c.Status = domainchore.StatusCompleted
	c.LastCompletedAt = &now
	c.LastCompletedBy = completedBy

	if err := s.repo.Update(ctx, c); err != nil {
		return err
	}

	// Schedule next occurrence if recurring
	nextDue := c.NextDueDate(now)
	if nextDue != nil {
		nextChore := &domainchore.Chore{
			ID:             uuid.NewString(),
			Title:          c.Title,
			Description:    c.Description,
			AreaID:         c.AreaID,
			AssignedUserID: c.AssignedUserID,
			Priority:       c.Priority,
			DueDate:        nextDue,
			RecurrenceType: c.RecurrenceType,
			RecurrenceRule:     c.RecurrenceRule,
			RecurrenceParentID: c.ID,
			Status:             domainchore.StatusPending,
		}
		if err := s.repo.Create(ctx, nextChore); err != nil {
			slog.Warn("chores: failed to spawn next recurring chore instance", "error", err)
		}
	}

	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.NotificationCreated,
			OccurredAt: now,
			Source:     "domus.chores",
			Payload: map[string]any{
				"title":    "Faccenda Completata",
				"message":  c.Title,
				"type":     "success",
				"chore_id": c.ID,
			},
		})
	}

	return nil
}

// ReopenTask restores a completed chore and removes only its next generated
// occurrence when that occurrence is still pending or overdue.
func (s *Service) ReopenTask(ctx context.Context, id string) error {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if c.Status != domainchore.StatusCompleted {
		return nil
	}

	c.Status = domainchore.StatusPending
	c.LastCompletedAt = nil
	c.LastCompletedBy = ""
	return s.repo.ReopenCompleted(ctx, c)
}

// Scheduler periodically checks for due chores and dispatches reminders.
type Scheduler struct {
	repo     domainchore.Repository
	bus      events.Bus
	interval time.Duration
	stopCh   chan struct{}
	wg       sync.WaitGroup
	mu       sync.Mutex
	running  bool
}

// NewScheduler constructs a background worker for chore reminders.
func NewScheduler(repo domainchore.Repository, bus events.Bus, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = 1 * time.Minute
	}
	return &Scheduler{
		repo:     repo,
		bus:      bus,
		interval: interval,
		stopCh:   make(chan struct{}),
	}
}

// Start begins the background check loop.
func (s *Scheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return errors.New("scheduler already running")
	}
	s.running = true
	s.mu.Unlock()

	s.wg.Add(1)
	go s.loop()
	return nil
}

// Stop terminates the reminder check loop.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	close(s.stopCh)
	s.mu.Unlock()

	s.wg.Wait()
}

func (s *Scheduler) loop() {
	defer s.wg.Done()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	// Initial immediate check
	_ = s.CheckDueChores(context.Background())

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			_ = s.CheckDueChores(context.Background())
		}
	}
}

// CheckDueChores evaluates overdue tasks and broadcasts notifications.
func (s *Scheduler) CheckDueChores(ctx context.Context) error {
	now := time.Now().UTC()
	overdue, err := s.repo.GetPendingDueBefore(ctx, now)
	if err != nil {
		return err
	}

	for _, c := range overdue {
		c.Status = domainchore.StatusOverdue
		if err := s.repo.Update(ctx, c); err != nil {
			continue
		}

		if s.bus != nil {
			title := "Promemoria Faccenda: " + c.Title
			msg := c.Description
			targetUser := c.AssignedUserID
			broadcast := false
			if targetUser == "" {
				broadcast = true
				title = "Faccenda Familiare in Scadenza: " + c.Title
				if msg == "" {
					msg = "Faccenda non assegnata: aperta a tutta la famiglia!"
				}
			}

			_ = s.bus.Publish(ctx, events.Event{
				ID:         uuid.NewString(),
				Type:       events.NotificationCreated,
				OccurredAt: now,
				Source:     "domus.chores",
				Payload: map[string]any{
					"title":            title,
					"message":          msg,
					"type":             "warning",
					"chore_id":         c.ID,
					"notification_kind": "task_due",
					"task_name":        c.Title,
					"due_date":         c.DueDate.UTC().Format(time.RFC3339Nano),
					"user_id":          targetUser,
					"broadcast_family": broadcast,
				},
			})
		}
	}

	return nil
}
