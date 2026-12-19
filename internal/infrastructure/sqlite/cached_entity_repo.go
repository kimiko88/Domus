// Package sqlite provides SQLite persistence and cached repository decorators.
package sqlite

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
)

// CachedEntityRepository decorates an entity.Repository with an in-memory, thread-safe cache
// to deliver sub-50-microsecond reads and alleviate SQLite query load under high telemetry.
// DefaultEntityCacheTTL bounds how long a warmed entry may be served without
// re-reading SQLite, so writes that bypass this decorator (direct SQL, a
// second process) become visible instead of stale forever (C15).
const DefaultEntityCacheTTL = 60 * time.Second

type CachedEntityRepository struct {
	base        entity.Repository
	mu          sync.RWMutex
	byID        map[string]*entity.Entity
	byKey       map[string]*entity.Entity
	populated   bool
	populatedAt time.Time
	ttl         time.Duration
	// warming/dirtyIDs track mutations that land while WarmUp's snapshot
	// query is in flight, so the (older) snapshot cannot overwrite them.
	warming  bool
	dirtyIDs map[string]struct{}
}

// NewCachedEntityRepository creates a new CachedEntityRepository.
func NewCachedEntityRepository(base entity.Repository) *CachedEntityRepository {
	return &CachedEntityRepository{
		base:  base,
		byID:  make(map[string]*entity.Entity),
		byKey: make(map[string]*entity.Entity),
		ttl:   DefaultEntityCacheTTL,
	}
}

// WarmUp preloads all entities from SQLite into memory. The snapshot query
// runs without holding the cache lock; mutations landing during it are
// tracked and win over the older snapshot rows.
func (c *CachedEntityRepository) WarmUp(ctx context.Context) error {
	c.mu.Lock()
	c.warming = true
	c.dirtyIDs = make(map[string]struct{})
	c.mu.Unlock()

	entities, err := c.base.List(ctx, entity.ListFilter{})

	c.mu.Lock()
	defer c.mu.Unlock()
	dirty := c.dirtyIDs
	c.warming = false
	c.dirtyIDs = nil
	if err != nil {
		return err
	}

	byID := make(map[string]*entity.Entity, len(entities))
	for _, e := range entities {
		if _, isDirty := dirty[e.ID]; isDirty {
			continue // mutated (or deleted) after the snapshot was taken
		}
		byID[e.ID] = cloneEntity(e)
	}
	for id := range dirty {
		if current, ok := c.byID[id]; ok {
			byID[id] = current
		}
	}
	c.byID = byID
	c.rebuildKeyIndexLocked()
	c.populated = true
	c.populatedAt = time.Now()
	return nil
}

// Invalidate drops the warmed snapshot; the next reads fall back to SQLite.
// Callers that write entities through another path can force visibility
// without waiting for the TTL.
func (c *CachedEntityRepository) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byID = make(map[string]*entity.Entity)
	c.byKey = make(map[string]*entity.Entity)
	c.populated = false
	c.populatedAt = time.Time{}
}

func (c *CachedEntityRepository) rebuildKeyIndexLocked() {
	c.byKey = make(map[string]*entity.Entity, len(c.byID))
	for _, e := range c.byID {
		c.byKey[e.EntityKey] = e
	}
}

func (c *CachedEntityRepository) freshLocked() bool {
	return c.populated && (c.ttl <= 0 || time.Since(c.populatedAt) < c.ttl)
}

func (c *CachedEntityRepository) markDirtyLocked(id string) {
	if c.warming {
		c.dirtyIDs[id] = struct{}{}
	}
}

// storeLocked inserts e, removing a stale key mapping when the entity was
// renamed or another entity previously owned the key.
func (c *CachedEntityRepository) storeLocked(e *entity.Entity) {
	cloned := cloneEntity(e)
	if old, ok := c.byID[cloned.ID]; ok && old.EntityKey != cloned.EntityKey {
		if mapped, ok := c.byKey[old.EntityKey]; ok && mapped.ID == cloned.ID {
			delete(c.byKey, old.EntityKey)
		}
	}
	c.byID[cloned.ID] = cloned
	c.byKey[cloned.EntityKey] = cloned
	c.markDirtyLocked(cloned.ID)
}

// Create persists the entity to SQLite and adds it to the cache.
func (c *CachedEntityRepository) Create(ctx context.Context, e *entity.Entity) error {
	if err := c.base.Create(ctx, e); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.storeLocked(e)
	return nil
}

// GetByID returns the entity by ID from memory cache, falling back to SQLite if absent.
func (c *CachedEntityRepository) GetByID(ctx context.Context, id string) (*entity.Entity, error) {
	c.mu.RLock()
	if c.freshLocked() {
		if e, ok := c.byID[id]; ok {
			res := cloneEntity(e)
			c.mu.RUnlock()
			return res, nil
		}
	}
	c.mu.RUnlock()

	e, err := c.base.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.storeLocked(e)
	c.mu.Unlock()

	return cloneEntity(e), nil
}

// GetByKey returns the entity by entity_key from memory cache, falling back to SQLite if absent.
func (c *CachedEntityRepository) GetByKey(ctx context.Context, key string) (*entity.Entity, error) {
	c.mu.RLock()
	if c.freshLocked() {
		if e, ok := c.byKey[key]; ok {
			res := cloneEntity(e)
			c.mu.RUnlock()
			return res, nil
		}
	}
	c.mu.RUnlock()

	e, err := c.base.GetByKey(ctx, key)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.storeLocked(e)
	c.mu.Unlock()

	return cloneEntity(e), nil
}

// List returns filtered entities. If the cache is warm, filtering is done directly in memory.
func (c *CachedEntityRepository) List(ctx context.Context, filter entity.ListFilter) ([]*entity.Entity, error) {
	c.mu.RLock()
	populated, fresh := c.populated, c.freshLocked()
	c.mu.RUnlock()
	if !populated {
		return c.base.List(ctx, filter)
	}
	if !fresh {
		// Bounded staleness: re-warm from SQLite instead of serving the
		// snapshot forever.
		if err := c.WarmUp(ctx); err != nil {
			return nil, err
		}
	}
	c.mu.RLock()

	var results []*entity.Entity
	for _, e := range c.byID {
		if filter.Domain != "" && !strings.EqualFold(e.Domain, filter.Domain) {
			continue
		}
		if filter.AreaID != "" && e.AreaID != filter.AreaID {
			continue
		}
		if filter.DeviceID != "" && e.DeviceID != filter.DeviceID {
			continue
		}
		if filter.Writable != nil && e.Writable != *filter.Writable {
			continue
		}
		results = append(results, cloneEntity(e))
	}
	c.mu.RUnlock()

	return results, nil
}

// Update persists updates to SQLite and updates the cache from the row as
// actually persisted (the base Update writes metadata fields only, so
// caching the caller's struct verbatim would invent state/key changes the
// database never stored).
func (c *CachedEntityRepository) Update(ctx context.Context, e *entity.Entity) error {
	if err := c.base.Update(ctx, e); err != nil {
		return err
	}
	persisted, err := c.base.GetByID(ctx, e.ID)
	if err != nil {
		c.mu.Lock()
		c.markDirtyLocked(e.ID)
		if old, ok := c.byID[e.ID]; ok {
			if mapped, ok := c.byKey[old.EntityKey]; ok && mapped.ID == e.ID {
				delete(c.byKey, old.EntityKey)
			}
			delete(c.byID, e.ID)
		}
		c.mu.Unlock()
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.storeLocked(persisted)
	return nil
}

// UpdateState writes state updates to SQLite and updates the cached entity fields.
func (c *CachedEntityRepository) UpdateState(ctx context.Context, id string, stateJSON, attributesJSON string, available bool, at time.Time) error {
	c.mu.RLock()
	if current, ok := c.byID[id]; ok && at.Before(current.LastUpdatedAt) {
		c.mu.RUnlock()
		return nil // out-of-order telemetry must not regress newer state
	}
	c.mu.RUnlock()
	if err := c.base.UpdateState(ctx, id, stateJSON, attributesJSON, available, at); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.markDirtyLocked(id)
	if e, ok := c.byID[id]; ok {
		if e.State != stateJSON {
			e.LastChangedAt = at
		}
		e.State = stateJSON
		e.Attributes = attributesJSON
		e.Available = available
		e.LastUpdatedAt = at
	}
	return nil
}

// Delete removes an entity from SQLite and the in-memory cache.
func (c *CachedEntityRepository) Delete(ctx context.Context, id string) error {
	if err := c.base.Delete(ctx, id); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.markDirtyLocked(id)
	c.markDirtyLocked(id)
	if e, ok := c.byID[id]; ok {
		// Only drop the key mapping if it still points at this entity; a
		// newer entity may have reused the key.
		if mapped, ok := c.byKey[e.EntityKey]; ok && mapped.ID == id {
			delete(c.byKey, e.EntityKey)
		}
		delete(c.byID, id)
	}
	return nil
}

func cloneEntity(e *entity.Entity) *entity.Entity {
	if e == nil {
		return nil
	}
	cloned := *e
	return &cloned
}
