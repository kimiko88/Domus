package events

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Canonical payload contract (P1, audit C07).
//
// CommandRequested payloads MUST carry:
//   - "entity_key": string, the stable "domain.name" key integrations route on
//   - "service":    string, e.g. "turn_on", "turn_off", "set_temperature"
//   - "params":     map[string]any (may be empty, never omitted by producers)
//   - "entity_id":  string, optional; the opaque repository ID when known.
//     It is NOT a routing key: consumers must prefer entity_key.
//
// EntityStateChanged payloads MUST carry:
//   - "entity_key": string
//   - "state":      string, the new state ("on", "off", "21.5", ...)
//   - "entity_id":  string, optional repository ID
//   - "attributes": map[string]any, optional
//   - "available":  bool, optional
//
// Legacy aliases ("command" for "service", an entity key smuggled in
// "entity_id", "new_state" for "state") are accepted by the parsers below so
// old producers keep working, but new producers must emit the canonical form
// via CommandPayload.Map / StatePayload.Map. Contract tests in this package
// pin both directions.

// CommandPayload is the canonical CommandRequested payload.
type CommandPayload struct {
	EntityKey string         `json:"entity_key"`
	EntityID  string         `json:"entity_id,omitempty"`
	Service   string         `json:"service"`
	Params    map[string]any `json:"params"`
}

// Map renders the payload in the map form existing consumers expect.
// Extra keys are merged in (they never override canonical keys).
func (c CommandPayload) Map(extra map[string]any) map[string]any {
	params := c.Params
	if params == nil {
		params = map[string]any{}
	}
	m := map[string]any{
		"entity_key": c.EntityKey,
		"service":    c.Service,
		"params":     params,
	}
	if c.EntityID != "" {
		m["entity_id"] = c.EntityID
	}
	for k, v := range extra {
		if _, canonical := m[k]; !canonical {
			m[k] = v
		}
	}
	return m
}

// StatePayload is the canonical EntityStateChanged payload.
type StatePayload struct {
	EntityKey  string         `json:"entity_key"`
	EntityID   string         `json:"entity_id,omitempty"`
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes,omitempty"`
	Available  *bool          `json:"available,omitempty"`
}

// Map renders the payload in the map form existing consumers expect.
func (s StatePayload) Map(extra map[string]any) map[string]any {
	m := map[string]any{
		"entity_key": s.EntityKey,
		"state":      s.State,
	}
	if s.EntityID != "" {
		m["entity_id"] = s.EntityID
	}
	if s.Attributes != nil {
		m["attributes"] = s.Attributes
	}
	if s.Available != nil {
		m["available"] = *s.Available
	}
	for k, v := range extra {
		if _, canonical := m[k]; !canonical {
			m[k] = v
		}
	}
	return m
}

// payloadMap normalizes a payload (map, struct, or JSON-marshalable value)
// into map form. It returns nil for nil/unmarshalable payloads.
func payloadMap(payload any) map[string]any {
	if payload == nil {
		return nil
	}
	if m, ok := payload.(map[string]any); ok {
		return m
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil
	}
	return m
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// LooksLikeEntityKey reports whether s has the "domain.name" shape. It lets
// parsers recover legacy payloads that put the entity key in "entity_id"
// without mistaking an opaque repository ID (UUID etc.) for a key.
func LooksLikeEntityKey(s string) bool {
	domain, name, ok := strings.Cut(s, ".")
	return ok && domain != "" && name != "" && !strings.ContainsAny(s, " \t")
}

// ParseCommand extracts a CommandPayload from any historical payload shape.
// Top-level parameter keys used by older producers (brightness, temperature,
// value, hvac_mode, ...) are folded into Params when params does not already
// carry them. ok is false when no routable entity key or no service exists.
func ParseCommand(payload any) (cmd CommandPayload, ok bool) {
	m := payloadMap(payload)
	if m == nil {
		return CommandPayload{}, false
	}
	cmd.EntityKey = stringField(m, "entity_key")
	cmd.EntityID = stringField(m, "entity_id")
	if cmd.EntityKey == "" && LooksLikeEntityKey(cmd.EntityID) {
		cmd.EntityKey = cmd.EntityID
	}
	cmd.Service = stringField(m, "service", "command")
	if cmd.EntityKey == "" || cmd.Service == "" {
		return CommandPayload{}, false
	}
	cmd.Params = map[string]any{}
	if params, isMap := m["params"].(map[string]any); isMap {
		for k, v := range params {
			cmd.Params[k] = v
		}
	}
	// Fold legacy top-level parameters into params.
	for _, k := range []string{"brightness", "temperature", "value", "hvac_mode", "fan_mode", "color_temp", "position", "volume"} {
		if v, present := m[k]; present {
			if _, exists := cmd.Params[k]; !exists {
				cmd.Params[k] = v
			}
		}
	}
	return cmd, true
}

// ParseState extracts a StatePayload from any historical payload shape.
// ok is false when no entity key can be determined.
func ParseState(payload any) (st StatePayload, ok bool) {
	m := payloadMap(payload)
	if m == nil {
		return StatePayload{}, false
	}
	st.EntityKey = stringField(m, "entity_key")
	st.EntityID = stringField(m, "entity_id")
	if st.EntityKey == "" && LooksLikeEntityKey(st.EntityID) {
		st.EntityKey = st.EntityID
	}
	if st.EntityKey == "" {
		return StatePayload{}, false
	}
	switch v := m["state"].(type) {
	case string:
		st.State = v
	case nil:
		switch nv := m["new_state"].(type) {
		case string:
			st.State = nv
		case bool:
			if nv {
				st.State = "on"
			} else {
				st.State = "off"
			}
		case float64:
			st.State = fmt.Sprintf("%v", nv)
		}
	default:
		st.State = fmt.Sprintf("%v", v)
	}
	if attrs, isMap := m["attributes"].(map[string]any); isMap {
		st.Attributes = attrs
	}
	if avail, isBool := m["available"].(bool); isBool {
		st.Available = &avail
	}
	return st, true
}
