// Package scene defines the scene domain model and validation rules.
package scene

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrSceneNotFound  = errors.New("scene: not found")
	ErrInvalidName    = errors.New("scene: name cannot be empty")
	ErrMissingActions = errors.New("scene: at least one action is required")
)

// Action defines an action executed when a scene is activated.
type Action struct {
	EntityKey string         `json:"entity_key"`
	Service   string         `json:"service"` // e.g. "turn_on", "turn_off"
	Params    map[string]any `json:"params,omitempty"`
}

// Scene represents a predefined group state of multiple entities.
type Scene struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Icon      string    `json:"icon,omitempty"`
	Actions   []Action  `json:"actions"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Validate checks scene invariants.
func (s *Scene) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return ErrInvalidName
	}
	if len(s.Actions) == 0 {
		return ErrMissingActions
	}
	if len(s.Actions) > 256 {
		return fmt.Errorf("scene: at most 256 actions allowed")
	}
	seen := make(map[string]struct{}, len(s.Actions))
	for _, act := range s.Actions {
		key := strings.TrimSpace(act.EntityKey)
		if key == "" || !strings.Contains(key, ".") {
			return fmt.Errorf("scene: action entity_key %q must follow domain.name format", act.EntityKey)
		}
		if strings.TrimSpace(act.Service) == "" {
			return fmt.Errorf("scene: action for %q requires a service", key)
		}
		if _, dup := seen[key]; dup {
			// Two commands for one entity in a scene: the second silently
			// wins, which is never what the author meant.
			return fmt.Errorf("scene: duplicate action for entity %q", key)
		}
		seen[key] = struct{}{}
	}
	return nil
}
