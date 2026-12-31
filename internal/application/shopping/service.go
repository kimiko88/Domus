package shopping

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	domainShop "github.com/domus-hub/domus/internal/domain/shopping"
	"github.com/google/uuid"
)

type Repository interface {
	SaveItem(ctx context.Context, item *domainShop.Item) error
	GetItem(ctx context.Context, id string) (*domainShop.Item, error)
	ListItems(ctx context.Context) ([]*domainShop.Item, error)
	DeleteItem(ctx context.Context, id string) error
	ClearCompleted(ctx context.Context) (int, error)
}

type MemoryRepository struct {
	mu    sync.RWMutex
	items map[string]*domainShop.Item
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		items: make(map[string]*domainShop.Item),
	}
}

func (m *MemoryRepository) SaveItem(ctx context.Context, item *domainShop.Item) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[item.ID] = item
	return nil
}

func (m *MemoryRepository) GetItem(ctx context.Context, id string) (*domainShop.Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	it, ok := m.items[id]
	if !ok {
		return nil, fmt.Errorf("shopping item not found: %s", id)
	}
	return it, nil
}

func (m *MemoryRepository) ListItems(ctx context.Context) ([]*domainShop.Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*domainShop.Item, 0, len(m.items))
	for _, it := range m.items {
		list = append(list, it)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Completed != list[j].Completed {
			return !list[i].Completed
		}
		if list[i].Position != list[j].Position {
			return list[i].Position < list[j].Position
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

func (m *MemoryRepository) DeleteItem(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, id)
	return nil
}

func (m *MemoryRepository) ClearCompleted(ctx context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for k, it := range m.items {
		if it.Completed {
			delete(m.items, k)
			count++
		}
	}
	return count, nil
}

type Service struct {
	repo Repository
	bus  events.Bus
}

func NewService(repo Repository, bus events.Bus) *Service {
	return &Service{
		repo: repo,
		bus:  bus,
	}
}

func (s *Service) AddItem(ctx context.Context, name, quantity string, category domainShop.Category, addedBy string) (*domainShop.Item, error) {
	return s.AddItemWithStore(ctx, name, quantity, category, "", addedBy)
}

func (s *Service) AddItemWithStore(ctx context.Context, name, quantity string, category domainShop.Category, supermarket, addedBy string) (*domainShop.Item, error) {
	if category == "" {
		category = domainShop.CategoryGrocery
	}
	if addedBy == "" {
		addedBy = "Famiglia"
	}

	it := &domainShop.Item{
		ID:          "shop_" + uuid.NewString()[:8],
		Name:        name,
		Quantity:    quantity,
		Category:    category,
		Supermarket: supermarket,
		Completed:   false,
		AddedBy:     addedBy,
		CreatedAt:   time.Now().UTC(),
	}

	if err := s.repo.SaveItem(ctx, it); err != nil {
		return nil, err
	}

	s.publish(ctx, "shopping.item_added", it)
	return it, nil
}

func (s *Service) ToggleItem(ctx context.Context, id, completedBy string) (*domainShop.Item, error) {
	it, err := s.repo.GetItem(ctx, id)
	if err != nil {
		return nil, err
	}

	it.Completed = !it.Completed
	now := time.Now().UTC()
	if it.Completed {
		it.CompletedAt = &now
		if completedBy != "" {
			it.CompletedBy = &completedBy
		}
	} else {
		it.CompletedAt = nil
		it.CompletedBy = nil
	}

	if err := s.repo.SaveItem(ctx, it); err != nil {
		return nil, err
	}

	s.publish(ctx, "shopping.item_toggled", it)
	return it, nil
}

// UpdateItem changes the supermarket and/or persistent display position of an item.
func (s *Service) UpdateItem(ctx context.Context, id string, supermarket *string, position *int) (*domainShop.Item, error) {
	it, err := s.repo.GetItem(ctx, id)
	if err != nil {
		return nil, err
	}
	if supermarket != nil {
		it.Supermarket = strings.TrimSpace(*supermarket)
	}
	if position != nil {
		if *position < 0 {
			return nil, fmt.Errorf("shopping position cannot be negative")
		}
		it.Position = *position
	}
	if err := s.repo.SaveItem(ctx, it); err != nil {
		return nil, err
	}
	s.publish(ctx, "shopping.item_updated", it)
	return it, nil
}

// ReorderItems persists a complete, duplicate-free ordering of the current list.
func (s *Service) ReorderItems(ctx context.Context, ids []string) ([]*domainShop.Item, error) {
	current, err := s.repo.ListItems(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) != len(current) {
		return nil, fmt.Errorf("reorder must include every shopping item exactly once")
	}
	byID := make(map[string]*domainShop.Item, len(current))
	for _, item := range current {
		byID[item.ID] = item
	}
	seen := make(map[string]struct{}, len(ids))
	ordered := make([]*domainShop.Item, 0, len(ids))
	for position, id := range ids {
		item, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown shopping item in reorder: %s", id)
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, fmt.Errorf("duplicate shopping item in reorder: %s", id)
		}
		seen[id] = struct{}{}
		item.Position = position
		ordered = append(ordered, item)
	}
	for _, item := range ordered {
		if err := s.repo.SaveItem(ctx, item); err != nil {
			return nil, err
		}
	}
	s.publish(ctx, "shopping.items_reordered", map[string][]string{"ids": ids})
	return s.repo.ListItems(ctx)
}

func (s *Service) DeleteItem(ctx context.Context, id string) error {
	if err := s.repo.DeleteItem(ctx, id); err != nil {
		return err
	}
	s.publish(ctx, "shopping.item_deleted", map[string]string{"id": id})
	return nil
}

func (s *Service) ClearCompleted(ctx context.Context) (int, error) {
	count, err := s.repo.ClearCompleted(ctx)
	if err != nil {
		return 0, err
	}
	s.publish(ctx, "shopping.cleared_completed", map[string]int{"count": count})
	return count, nil
}

func (s *Service) ListItems(ctx context.Context) ([]*domainShop.Item, error) {
	return s.repo.ListItems(ctx)
}

func (s *Service) publish(ctx context.Context, eventType events.EventType, payload any) {
	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       eventType,
			Payload:    payload,
			OccurredAt: time.Now().UTC(),
		})
	}
}
