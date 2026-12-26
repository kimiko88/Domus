package shopping

import (
	"context"
	"fmt"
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

// IdempotentIntakeRepository atomically merges an active item with the same canonical identity.
type IdempotentIntakeRepository interface {
	IntakeItem(ctx context.Context, item *domainShop.Item) (*domainShop.Item, bool, error)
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
	if !item.Completed {
		for id, existing := range m.items {
			if id == item.ID || existing.Completed { continue }
			if domainShop.ItemIdentity(existing) == domainShop.ItemIdentity(item) {
				return domainShop.ErrDuplicateItem
			}
		}
	}
	m.items[item.ID] = item
	return nil
}

func (m *MemoryRepository) IntakeItem(ctx context.Context, item *domainShop.Item) (*domainShop.Item, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.items {
		if existing.Completed || domainShop.ItemIdentity(existing) != domainShop.ItemIdentity(item) { continue }
		merged, changed := domainShop.MergeQuantities(existing.Quantity, item.Quantity)
		if changed { existing.Quantity = merged }
		return existing, false, nil
	}
	if item.ID == "" { item.ID = "shop_" + uuid.NewString()[:8] }
	if item.CreatedAt.IsZero() { item.CreatedAt = time.Now().UTC() }
	m.items[item.ID] = item
	return item, true, nil
}

func (m *MemoryRepository) GetItem(ctx context.Context, id string) (*domainShop.Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	it, ok := m.items[id]
	if !ok {
		return nil, domainShop.ErrItemNotFound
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
	return list, nil
}

func (m *MemoryRepository) DeleteItem(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[id]; !ok { return domainShop.ErrItemNotFound }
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
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return nil, domainShop.ErrInvalidItem
	}
	quantity = strings.TrimSpace(quantity)
	supermarket = strings.TrimSpace(supermarket)
	if category == "" { category = domainShop.CategoryGrocery }
	if addedBy == "" { addedBy = "Famiglia" }

	item := &domainShop.Item{
		ID: "shop_" + uuid.NewString()[:8],
		Name: name,
		Quantity: quantity,
		Category: category,
		Supermarket: supermarket,
		Completed: false,
		AddedBy: addedBy,
		CreatedAt: time.Now().UTC(),
	}
	if intakeRepo, ok := s.repo.(IdempotentIntakeRepository); ok {
		saved, created, err := intakeRepo.IntakeItem(ctx, item)
		if err != nil { return nil, err }
		if created { s.publish(ctx, "shopping.item_added", saved) } else { s.publish(ctx, "shopping.item_updated", saved) }
		return saved, nil
	}

	// Safe fallback for non-transactional repository adapters.
	existingItems, err := s.repo.ListItems(ctx)
	if err != nil { return nil, err }
	for _, existing := range existingItems {
		if existing.Completed || domainShop.ItemIdentity(existing) != domainShop.ItemIdentity(item) { continue }
		merged, changed := domainShop.MergeQuantities(existing.Quantity, item.Quantity)
		if changed {
			existing.Quantity = merged
			if err := s.repo.SaveItem(ctx, existing); err != nil { return nil, err }
			s.publish(ctx, "shopping.item_updated", existing)
		}
		return existing, nil
	}
	if err := s.repo.SaveItem(ctx, item); err != nil { return nil, err }
	s.publish(ctx, "shopping.item_added", item)
	return item, nil
}

// UpdateItem changes the editable fields of a shopping-list record while preserving completion metadata.
func (s *Service) GetItem(ctx context.Context, id string) (*domainShop.Item, error) {
	return s.repo.GetItem(ctx, id)
}

func (s *Service) UpdateItem(ctx context.Context, id, name, quantity string, category domainShop.Category, supermarket string) (*domainShop.Item, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return nil, fmt.Errorf("shopping: item name is required and must be at most 200 characters")
	}
	it, err := s.repo.GetItem(ctx, id)
	if err != nil {
		return nil, err
	}
	if category == "" {
		category = it.Category
	}
	it.Name = name
	it.Quantity = strings.TrimSpace(quantity)
	it.Category = category
	it.Supermarket = strings.TrimSpace(supermarket)
	if !it.Completed {
		items, listErr := s.repo.ListItems(ctx)
		if listErr != nil { return nil, listErr }
		for _, other := range items {
			if other.ID != it.ID && !other.Completed && domainShop.ItemIdentity(other) == domainShop.ItemIdentity(it) {
				return nil, domainShop.ErrDuplicateItem
			}
		}
	}
	if err := s.repo.SaveItem(ctx, it); err != nil {
		return nil, err
	}
	s.publish(ctx, "shopping.item_updated", it)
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

type ImportItem struct {
	Name        string              `json:"name"`
	Quantity    string              `json:"quantity"`
	Category    domainShop.Category `json:"category"`
	Supermarket string              `json:"supermarket"`
	AddedBy     string              `json:"added_by"`
}

type ImportResult struct {
	Created int
	Updated int
	Items   []*domainShop.Item
}

func shoppingIdentity(item *domainShop.Item) string {
	return domainShop.ItemIdentity(item)
}

func mergeShoppingQuantity(existing, incoming string) (string, bool) {
	return domainShop.MergeQuantities(existing, incoming)
}

// ImportItems imports a JSON list in one application operation. Active duplicate
// products are merged; completed records are left intact and a new active item is created.
func (s *Service) ImportItems(ctx context.Context, entries []ImportItem) (*ImportResult, error) {
	if len(entries) == 0 || len(entries) > 100 {
		return nil, fmt.Errorf("shopping: import must contain between 1 and 100 items")
	}
	for i := range entries {
		entries[i].Name = strings.TrimSpace(entries[i].Name)
		if entries[i].Name == "" || len(entries[i].Name) > 200 {
			return nil, fmt.Errorf("shopping: every imported item must have a name of at most 200 characters")
		}
	}
	items, err := s.repo.ListItems(ctx)
	if err != nil { return nil, err }
	active := make(map[string]*domainShop.Item)
	for _, item := range items {
		if !item.Completed { active[shoppingIdentity(item)] = item }
	}
	result := &ImportResult{Items: make([]*domainShop.Item, 0, len(entries))}
	for _, entry := range entries {
		entry.Name = strings.TrimSpace(entry.Name)
		if entry.Name == "" || len(entry.Name) > 200 {
			return nil, fmt.Errorf("shopping: every imported item must have a name of at most 200 characters")
		}
		if entry.Category == "" { entry.Category = domainShop.CategoryGrocery }
		if entry.AddedBy == "" { entry.AddedBy = "Import JSON" }
		probe := &domainShop.Item{Name: entry.Name, Category: entry.Category, Supermarket: entry.Supermarket}
		key := shoppingIdentity(probe)
		if existing := active[key]; existing != nil {
			merged, changed := mergeShoppingQuantity(existing.Quantity, entry.Quantity)
			if changed {
				existing.Quantity = merged
				if err := s.repo.SaveItem(ctx, existing); err != nil { return nil, err }
				s.publish(ctx, "shopping.item_updated", existing)
				result.Updated++
			}
			result.Items = append(result.Items, existing)
			continue
		}
		created, err := s.AddItemWithStore(ctx, entry.Name, entry.Quantity, entry.Category, entry.Supermarket, entry.AddedBy)
		if err != nil { return nil, err }
		active[key] = created
		result.Created++
		result.Items = append(result.Items, created)
	}
	return result, nil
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
