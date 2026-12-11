package chore

import (
	"context"
	"testing"
	"time"

	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockChoreRepo struct {
	items map[string]*domainchore.Chore
}

func newMockChoreRepo() *mockChoreRepo {
	return &mockChoreRepo{items: make(map[string]*domainchore.Chore)}
}

func (m *mockChoreRepo) Create(ctx context.Context, c *domainchore.Chore) error {
	m.items[c.ID] = c
	return nil
}

func (m *mockChoreRepo) GetByID(ctx context.Context, id string) (*domainchore.Chore, error) {
	if c, ok := m.items[id]; ok {
		return c, nil
	}
	return nil, domainchore.ErrChoreNotFound
}

func (m *mockChoreRepo) List(ctx context.Context, f domainchore.Filter) ([]*domainchore.Chore, error) {
	var res []*domainchore.Chore
	for _, c := range m.items {
		res = append(res, c)
	}
	return res, nil
}

func (m *mockChoreRepo) Update(ctx context.Context, c *domainchore.Chore) error {
	m.items[c.ID] = c
	return nil
}

func (m *mockChoreRepo) ReopenCompleted(ctx context.Context, c *domainchore.Chore) error {
	if _, ok := m.items[c.ID]; !ok {
		return domainchore.ErrChoreNotFound
	}
	m.items[c.ID] = c
	for id, candidate := range m.items {
		if candidate.RecurrenceParentID == c.ID &&
			(candidate.Status == domainchore.StatusPending || candidate.Status == domainchore.StatusOverdue) {
			delete(m.items, id)
		}
	}
	return nil
}

func (m *mockChoreRepo) Delete(ctx context.Context, id string) error {
	delete(m.items, id)
	return nil
}

func (m *mockChoreRepo) GetPendingDueBefore(ctx context.Context, cutoff time.Time) ([]*domainchore.Chore, error) {
	var res []*domainchore.Chore
	for _, c := range m.items {
		if c.Status == domainchore.StatusPending && c.DueDate != nil && c.DueDate.Before(cutoff) {
			res = append(res, c)
		}
	}
	return res, nil
}

type mockBus struct {
	events []events.Event
}

func (b *mockBus) Publish(ctx context.Context, evt events.Event) error {
	b.events = append(b.events, evt)
	return nil
}
func (b *mockBus) Subscribe(eventType events.EventType, handler events.Handler) func() {
	return func() {}
}
func (b *mockBus) SubscribeAll(handler events.Handler) func() {
	return func() {}
}

func TestChoreService_CreateTask(t *testing.T) {
	repo := newMockChoreRepo()
	svc := NewService(repo, nil)
	ctx := context.Background()

	t.Run("valid chore auto-generates ID", func(t *testing.T) {
		c := &domainchore.Chore{Title: "Pulizia vetri"}
		err := svc.CreateTask(ctx, c)
		require.NoError(t, err)
		assert.NotEmpty(t, c.ID)
		assert.Equal(t, domainchore.PriorityMedium, c.Priority)
		assert.Equal(t, domainchore.StatusPending, c.Status)
	})

	t.Run("invalid chore fails validation", func(t *testing.T) {
		c := &domainchore.Chore{Title: "   "}
		err := svc.CreateTask(ctx, c)
		assert.ErrorIs(t, err, domainchore.ErrInvalidTitle)
	})
}

func TestChoreService_CompleteTask(t *testing.T) {
	repo := newMockChoreRepo()
	bus := &mockBus{}
	svc := NewService(repo, bus)
	ctx := context.Background()

	t.Run("not found returns error", func(t *testing.T) {
		err := svc.CompleteTask(ctx, "non-existent-id", "admin")
		assert.ErrorIs(t, err, domainchore.ErrChoreNotFound)
	})

	t.Run("non recurring chore completes without spawning new instance", func(t *testing.T) {
		chore := &domainchore.Chore{
			ID:             "chore_single",
			Title:          "Cambio lampadina",
			RecurrenceType: domainchore.RecurrenceNone,
			Status:         domainchore.StatusPending,
		}
		_ = repo.Create(ctx, chore)

		err := svc.CompleteTask(ctx, "chore_single", "alice")
		require.NoError(t, err)

		updated := repo.items["chore_single"]
		assert.Equal(t, domainchore.StatusCompleted, updated.Status)
		assert.Equal(t, "alice", updated.LastCompletedBy)
		assert.NotNil(t, updated.LastCompletedAt)
		assert.Equal(t, 1, len(repo.items))
	})

	t.Run("recurring chore completes and spawns next instance", func(t *testing.T) {
		due := time.Now().UTC().Add(-1 * time.Hour)
		chore := &domainchore.Chore{
			ID:             "chore_recurring",
			Title:          "Pulizia filtri condizionatore",
			DueDate:        &due,
			RecurrenceType: domainchore.RecurrenceWeekly,
			Status:         domainchore.StatusPending,
		}
		_ = repo.Create(ctx, chore)

		err := svc.CompleteTask(ctx, "chore_recurring", "bob")
		require.NoError(t, err)

		assert.Equal(t, domainchore.StatusCompleted, repo.items["chore_recurring"].Status)
		// Total items should now be 3 (chore_single, chore_recurring, + new recurring instance)
		assert.Equal(t, 3, len(repo.items))
	})
}

func TestChoreService_ReopenTask(t *testing.T) {
	repo := newMockChoreRepo()
	svc := NewService(repo, nil)
	ctx := context.Background()

	t.Run("restores completed chore and removes its generated next occurrence", func(t *testing.T) {
		doneAt := time.Now().UTC()
		completed := &domainchore.Chore{ID: "source", Title: "Pulire casa", RecurrenceType: domainchore.RecurrenceWeekly, Status: domainchore.StatusCompleted, LastCompletedAt: &doneAt, LastCompletedBy: "alice"}
		child := &domainchore.Chore{ID: "next", Title: completed.Title, RecurrenceType: completed.RecurrenceType, RecurrenceParentID: completed.ID, Status: domainchore.StatusPending}
		unrelated := &domainchore.Chore{ID: "unrelated", Title: completed.Title, Status: domainchore.StatusPending}
		require.NoError(t, repo.Create(ctx, completed))
		require.NoError(t, repo.Create(ctx, child))
		require.NoError(t, repo.Create(ctx, unrelated))

		require.NoError(t, svc.ReopenTask(ctx, completed.ID))
		assert.Equal(t, domainchore.StatusPending, repo.items[completed.ID].Status)
		assert.Nil(t, repo.items[completed.ID].LastCompletedAt)
		assert.Empty(t, repo.items[completed.ID].LastCompletedBy)
		assert.NotContains(t, repo.items, child.ID)
		assert.Contains(t, repo.items, unrelated.ID)
	})

	t.Run("pending chore is unchanged and missing chore is reported", func(t *testing.T) {
		pending := &domainchore.Chore{ID: "pending", Title: "Spolverare", Status: domainchore.StatusPending}
		require.NoError(t, repo.Create(ctx, pending))
		require.NoError(t, svc.ReopenTask(ctx, pending.ID))
		assert.Equal(t, domainchore.StatusPending, repo.items[pending.ID].Status)
		assert.ErrorIs(t, svc.ReopenTask(ctx, "missing"), domainchore.ErrChoreNotFound)
	})
}

func TestChoreScheduler_LifecycleAndDueCheck(t *testing.T) {
	repo := newMockChoreRepo()
	bus := &mockBus{}
	scheduler := NewScheduler(repo, bus, 20*time.Millisecond)

	ctx := context.Background()

	// 1. Double stop is safe
	scheduler.Stop()

	// 2. Add an overdue chore
	past := time.Now().UTC().Add(-10 * time.Minute)
	c := &domainchore.Chore{
		ID:          "chore_overdue",
		Title:       "Portare fuori il vetro",
		Description: "Bidone verde",
		DueDate:     &past,
		Status:      domainchore.StatusPending,
	}
	_ = repo.Create(ctx, c)

	// 3. Start scheduler
	err := scheduler.Start(ctx)
	require.NoError(t, err)

	// 4. Double start errors
	err = scheduler.Start(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already running")

	// Wait for loop tick
	time.Sleep(50 * time.Millisecond)

	// 5. Stop scheduler
	scheduler.Stop()

	assert.Equal(t, domainchore.StatusOverdue, repo.items["chore_overdue"].Status)
	assert.True(t, len(bus.events) >= 1)
	assert.Equal(t, events.NotificationCreated, bus.events[0].Type)
	payload, ok := bus.events[0].Payload.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, past.Format(time.RFC3339Nano), payload["due_date"])
}


type mockFamilyUserRepo struct { members []*user.User }
func (m *mockFamilyUserRepo) Create(context.Context, *user.User) error { return nil }
func (m *mockFamilyUserRepo) GetByID(context.Context, string) (*user.User, error) { return nil, user.ErrUserNotFound }
func (m *mockFamilyUserRepo) GetByUsername(context.Context, string) (*user.User, error) { return nil, user.ErrUserNotFound }
func (m *mockFamilyUserRepo) GetByPinCode(context.Context, string) (*user.User, error) { return nil, user.ErrUserNotFound }
func (m *mockFamilyUserRepo) List(context.Context) ([]*user.User, error) { return m.members, nil }
func (m *mockFamilyUserRepo) UpdateRole(context.Context, string, user.Role) error { return nil }
func (m *mockFamilyUserRepo) UpdatePermissions(context.Context, string, *user.UserPermissions) error { return nil }
func (m *mockFamilyUserRepo) Delete(context.Context, string) error { return nil }
func (m *mockFamilyUserRepo) Count(context.Context) (int, error) { return len(m.members), nil }

func TestChoreService_RotateAssignmentBalancesFamilyWorkload(t *testing.T) {
    ctx := context.Background()
    repo := newMockChoreRepo()
    now := time.Now().UTC()
    require.NoError(t, repo.Create(ctx, &domainchore.Chore{ID:"assigned-a",Title:"A",AssignedUserID:"alice",Status:domainchore.StatusPending,CreatedAt:now.Add(-3*time.Hour)}))
    require.NoError(t, repo.Create(ctx, &domainchore.Chore{ID:"assigned-b",Title:"B",AssignedUserID:"alice",Status:domainchore.StatusOverdue,CreatedAt:now.Add(-2*time.Hour)}))
    require.NoError(t, repo.Create(ctx, &domainchore.Chore{ID:"rotate-me",Title:"Rotate me",AssignedUserID:"alice",Status:domainchore.StatusPending}))
    members := &mockFamilyUserRepo{members: []*user.User{
        {ID:"alice",Username:"alice",Role:user.RoleAdmin,Enabled:true},
        {ID:"bob",Username:"bob",Role:user.RoleOperator,Enabled:true},
        {ID:"disabled",Username:"disabled",Role:user.RoleViewer,Enabled:false},
        {ID:"guest",Username:"guest",Role:user.RoleGuest,Enabled:true,IsGuest:true},
    }}
    svc := NewService(repo,nil).WithFamilyMembers(members)
    assigned, err := svc.RotateAssignment(ctx,"rotate-me")
    require.NoError(t,err)
    require.NotNil(t,assigned)
    assert.Equal(t,"bob",assigned.AssignedUserID,"member with the lowest active workload should receive the task")
    assert.Equal(t,"alice",repo.items["assigned-a"].AssignedUserID,"unrelated chores must not be modified")
}


func TestChoreService_RotateAssignmentWeightsUrgentWorkload(t *testing.T) {
    ctx:=context.Background()
    repo:=newMockChoreRepo()
    require.NoError(t,repo.Create(ctx,&domainchore.Chore{ID:"alice-urgent",Title:"Urgent repair",AssignedUserID:"alice",Priority:domainchore.PriorityUrgent,Status:domainchore.StatusPending}))
    require.NoError(t,repo.Create(ctx,&domainchore.Chore{ID:"bob-low-1",Title:"Light task 1",AssignedUserID:"bob",Priority:domainchore.PriorityLow,Status:domainchore.StatusPending}))
    require.NoError(t,repo.Create(ctx,&domainchore.Chore{ID:"bob-low-2",Title:"Light task 2",AssignedUserID:"bob",Priority:domainchore.PriorityLow,Status:domainchore.StatusPending}))
    require.NoError(t,repo.Create(ctx,&domainchore.Chore{ID:"rotate-weighted",Title:"New task",AssignedUserID:"alice",Priority:domainchore.PriorityMedium,Status:domainchore.StatusPending}))
    members:=&mockFamilyUserRepo{members:[]*user.User{
        {ID:"alice",Username:"alice",Role:user.RoleAdmin,Enabled:true},
        {ID:"bob",Username:"bob",Role:user.RoleOperator,Enabled:true},
    }}
    assigned,err:=NewService(repo,nil).WithFamilyMembers(members).RotateAssignment(ctx,"rotate-weighted")
    require.NoError(t,err)
    require.Equal(t,"bob",assigned.AssignedUserID,"two low-priority tasks should weigh less than one urgent task")
}
