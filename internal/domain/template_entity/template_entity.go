// Package template_entity defines the domain models and repository interface for computed template entities.
package template_entity

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	ErrNotFound        = errors.New("template_entity: not found")
	ErrInvalidID       = errors.New("template_entity: id cannot be empty")
	ErrInvalidEntityID = errors.New("template_entity: entity_id must follow domain.name format")
	ErrInvalidTemplate = errors.New("template_entity: state_template cannot be empty")
)

// TemplateEntity represents a dynamically calculated virtual entity whose state is derived
// from expressions referencing other entity states.
type TemplateEntity struct {
	ID                 string    `json:"id"`
	EntityID           string    `json:"entity_id"` // e.g. "sensor.potenza_totale"
	Domain             string    `json:"domain"`    // e.g. "sensor", "binary_sensor", "switch"
	Name               string    `json:"name"`
	StateTemplate      string    `json:"state_template"`
	AttributesTemplate string    `json:"attributes_template"`
	UnitOfMeasurement  string    `json:"unit_of_measurement,omitempty"`
	DeviceClass        string    `json:"device_class,omitempty"`
	Icon               string    `json:"icon,omitempty"`
	SourceEntityIDs    []string  `json:"source_entity_ids"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// Validate checks entity structural invariants.
func (e *TemplateEntity) Validate() error {
	if strings.TrimSpace(e.ID) == "" {
		return ErrInvalidID
	}
	parts := strings.Split(strings.TrimSpace(e.EntityID), ".")
	if len(parts) != 2 || !validEntityPart(parts[0]) || !validEntityPart(parts[1]) {
		return ErrInvalidEntityID
	}
	if e.Domain == "" {
		e.Domain = parts[0]
	} else if e.Domain != parts[0] {
		return errors.New("template_entity: domain must match the entity_id prefix")
	}
	if strings.TrimSpace(e.StateTemplate) == "" {
		return ErrInvalidTemplate
	}
	if len(e.StateTemplate) > 8192 || len(e.AttributesTemplate) > 8192 {
		return errors.New("template_entity: templates must be at most 8192 bytes")
	}
	if len(e.SourceEntityIDs) > 64 {
		return errors.New("template_entity: at most 64 source entities allowed")
	}
	seen := make(map[string]struct{}, len(e.SourceEntityIDs))
	for _, src := range e.SourceEntityIDs {
		sp := strings.Split(strings.TrimSpace(src), ".")
		if len(sp) != 2 || !validEntityPart(sp[0]) || !validEntityPart(sp[1]) {
			return errors.New("template_entity: source_entity_ids must follow domain.name format")
		}
		if _, dup := seen[src]; dup {
			return errors.New("template_entity: duplicate source entity " + src)
		}
		seen[src] = struct{}{}
	}
	return nil
}

func validEntityPart(part string) bool {
	if part == "" {
		return false
	}
	for _, r := range part {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// Repository persists template entity configurations.
type Repository interface {
	Create(ctx context.Context, e *TemplateEntity) error
	GetByID(ctx context.Context, id string) (*TemplateEntity, error)
	GetByEntityID(ctx context.Context, entityID string) (*TemplateEntity, error)
	List(ctx context.Context) ([]*TemplateEntity, error)
	Update(ctx context.Context, e *TemplateEntity) error
	Delete(ctx context.Context, id string) error
}
