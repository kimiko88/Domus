package tag

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/domain/tag"
	"github.com/google/uuid"
)

type Repository interface {
	SaveTag(ctx context.Context, t *tag.Tag) error
	UpdateTag(ctx context.Context, t *tag.Tag) error
	GetTagByTagID(ctx context.Context, tagID string) (*tag.Tag, error)
	ListTags(ctx context.Context) ([]*tag.Tag, error)
	DeleteTag(ctx context.Context, id string) error
}

type MemoryRepository struct {
	mu   sync.RWMutex
	tags map[string]*tag.Tag
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		tags: make(map[string]*tag.Tag),
	}
}

func (m *MemoryRepository) SaveTag(ctx context.Context, t *tag.Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.tags[t.TagID]; ok && existing.ID != t.ID {
		return tag.ErrTagAlreadyRegistered
	}
	for key, existing := range m.tags {
		if existing.ID == t.ID {
			delete(m.tags, key)
		}
	}
	m.tags[t.TagID] = t
	return nil
}

func (m *MemoryRepository) UpdateTag(ctx context.Context, t *tag.Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var oldKey string
	for key, existing := range m.tags {
		if existing.ID == t.ID {
			oldKey = key
			break
		}
	}
	if oldKey == "" {
		return tag.ErrTagNotFound
	}
	if existing, ok := m.tags[t.TagID]; ok && existing.ID != t.ID {
		return tag.ErrTagAlreadyRegistered
	}
	if oldKey != t.TagID {
		delete(m.tags, oldKey)
	}
	m.tags[t.TagID] = t
	return nil
}

func (m *MemoryRepository) GetTagByTagID(ctx context.Context, tagID string) (*tag.Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tags[tagID]
	if !ok {
		for _, v := range m.tags {
			if v.ID == tagID {
				return v, nil
			}
		}
		return nil, fmt.Errorf("tag not found: %s", tagID)
	}
	return t, nil
}

func (m *MemoryRepository) ListTags(ctx context.Context) ([]*tag.Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*tag.Tag, 0, len(m.tags))
	for _, t := range m.tags {
		list = append(list, t)
	}
	return list, nil
}

func (m *MemoryRepository) DeleteTag(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, existing := range m.tags {
		if existing.ID == id || key == id || existing.TagID == id {
			delete(m.tags, key)
			return nil
		}
	}
	return tag.ErrTagNotFound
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

func (s *Service) RegisterTag(ctx context.Context, name, tagID string, actionType tag.ActionType, targetID string) (*tag.Tag, error) {
	if err := validateTag(name, tagID, actionType, targetID); err != nil { return nil, err }
	tags, err := s.repo.ListTags(ctx)
	if err != nil { return nil, err }
	for _, existing := range tags {
		if strings.EqualFold(strings.TrimSpace(existing.TagID), strings.TrimSpace(tagID)) {
			return nil, tag.ErrTagAlreadyRegistered
		}
	}
	t := &tag.Tag{
		ID:             "tag_" + uuid.NewString()[:8],
		Name:           strings.TrimSpace(name),
		TagID:          strings.TrimSpace(tagID),
		ActionType:     actionType,
		ActionTargetID: targetID,
		CreatedAt:      time.Now().UTC(),
	}
	if err := s.repo.SaveTag(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

func validateTag(name, tagID string, actionType tag.ActionType, targetID string) error {
	name = strings.TrimSpace(name)
	tagID = strings.TrimSpace(tagID)
	targetID = strings.TrimSpace(targetID)
	if name == "" || len(name) > 120 || tagID == "" || len(tagID) > 512 || targetID == "" ||
		(actionType != tag.ActionTypeScene && actionType != tag.ActionTypeAutomation && actionType != tag.ActionTypeService) {
		return tag.ErrInvalidTag
	}
	return nil
}

func (s *Service) UpdateTag(ctx context.Context, id, name, tagID string, actionType tag.ActionType, targetID string) (*tag.Tag, error) {
	if err := validateTag(name, tagID, actionType, targetID); err != nil { return nil, err }
	tags, err := s.repo.ListTags(ctx)
	if err != nil { return nil, err }
	var current *tag.Tag
	for _, candidate := range tags {
		if candidate.ID == id || candidate.TagID == id { current = candidate; break }
	}
	if current == nil { return nil, tag.ErrTagNotFound }
	normalizedID := strings.TrimSpace(tagID)
	for _, candidate := range tags {
		if candidate.ID != current.ID && strings.EqualFold(strings.TrimSpace(candidate.TagID), normalizedID) {
			return nil, tag.ErrTagAlreadyRegistered
		}
	}
	current.Name = strings.TrimSpace(name)
	current.TagID = normalizedID
	current.ActionType = actionType
	current.ActionTargetID = strings.TrimSpace(targetID)
	if err := s.repo.UpdateTag(ctx, current); err != nil { return nil, err }
	return current, nil
}

func (s *Service) DeleteTag(ctx context.Context, id string) error {
	tags, err := s.repo.ListTags(ctx)
	if err != nil { return err }
	for _, candidate := range tags {
		if candidate.ID == id || candidate.TagID == id {
			return s.repo.DeleteTag(ctx, candidate.ID)
		}
	}
	return tag.ErrTagNotFound
}

func (s *Service) GetTag(ctx context.Context, id string) (*tag.Tag, error) {
	tags, err := s.repo.ListTags(ctx)
	if err != nil { return nil, err }
	for _, candidate := range tags {
		if candidate.ID == id || candidate.TagID == id { return candidate, nil }
	}
	return nil, tag.ErrTagNotFound
}

func (s *Service) ListTags(ctx context.Context) ([]*tag.Tag, error) {
	return s.repo.ListTags(ctx)
}

type ScanResult struct {
	Tag            *tag.Tag `json:"tag"`
	ActionExecuted bool     `json:"action_executed"`
	ScannedBy      string   `json:"scanned_by"`
}

func (s *Service) ScanTag(ctx context.Context, tagID, scannedBy string) (*ScanResult, error) {
	t, err := s.repo.GetTagByTagID(ctx, tagID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	t.LastScannedAt = &now
	_ = s.repo.SaveTag(ctx, t)

	res := &ScanResult{
		Tag:            t,
		ActionExecuted: true,
		ScannedBy:      scannedBy,
	}

	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.TagScanned,
			Payload:    res,
			OccurredAt: now,
			Source:     scannedBy,
		})
	}

	return res, nil
}
