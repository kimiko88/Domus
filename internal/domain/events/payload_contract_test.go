package events

import "testing"

// Contract tests for audit C07: every producer shape that historically
// existed must parse to the same canonical command/state, and canonical
// producers must emit exactly the keys consumers route on.

func TestParseCommand_Canonical(t *testing.T) {
	m := CommandPayload{EntityKey: "switch.ev", EntityID: "uuid-1", Service: "turn_off"}.Map(nil)
	if m["entity_key"] != "switch.ev" || m["service"] != "turn_off" {
		t.Fatalf("canonical map missing routing keys: %v", m)
	}
	if _, present := m["params"]; !present {
		t.Fatalf("canonical map must always carry params: %v", m)
	}
	cmd, ok := ParseCommand(m)
	if !ok || cmd.EntityKey != "switch.ev" || cmd.Service != "turn_off" || cmd.EntityID != "uuid-1" {
		t.Fatalf("canonical parse = %+v ok=%v", cmd, ok)
	}
}

func TestParseCommand_LegacyShapes(t *testing.T) {
	cases := []struct {
		name    string
		payload any
		key     string
		service string
	}{
		{"loadshedding command alias", map[string]any{"entity_key": "switch.ev", "command": "turn_off", "params": map[string]any{}}, "switch.ev", "turn_off"},
		{"vacation entity_id+command", map[string]any{"entity_id": "light.salotto", "command": "turn_on", "simulated": true}, "light.salotto", "turn_on"},
		{"brand tuya command alias", map[string]any{"entity_key": "switch.tuya", "command": "turn_on"}, "switch.tuya", "turn_on"},
		{"homekit both aliases", map[string]any{"entity_key": "light.hk", "command": "turn_on", "service": "turn_on"}, "light.hk", "turn_on"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, ok := ParseCommand(tc.payload)
			if !ok || cmd.EntityKey != tc.key || cmd.Service != tc.service {
				t.Fatalf("parse = %+v ok=%v, want %s/%s", cmd, ok, tc.key, tc.service)
			}
		})
	}
}

func TestParseCommand_TopLevelParamsFolded(t *testing.T) {
	// Cloud-assistant producers put brightness/temperature at top level.
	cmd, ok := ParseCommand(map[string]any{
		"entity_id": "uuid-9", "entity_key": "light.cucina", "service": "turn_on", "brightness": 80.0,
	})
	if !ok || cmd.Params["brightness"] != 80.0 {
		t.Fatalf("brightness not folded into params: %+v ok=%v", cmd, ok)
	}
	// Explicit params win over the legacy top-level copy.
	cmd, ok = ParseCommand(map[string]any{
		"entity_key": "climate.trv", "service": "set_temperature", "temperature": 30.0,
		"params": map[string]any{"temperature": 21.0},
	})
	if !ok || cmd.Params["temperature"] != 21.0 {
		t.Fatalf("params must win: %+v ok=%v", cmd, ok)
	}
}

func TestParseCommand_Unroutable(t *testing.T) {
	// An opaque repository ID alone is not a routing key.
	if _, ok := ParseCommand(map[string]any{"entity_id": "550e8400-e29b-41d4-a716-446655440000", "service": "turn_on"}); ok {
		t.Fatal("UUID entity_id must not be treated as entity_key")
	}
	if _, ok := ParseCommand(map[string]any{"entity_key": "switch.x"}); ok {
		t.Fatal("missing service must not parse")
	}
	if _, ok := ParseCommand(nil); ok {
		t.Fatal("nil payload must not parse")
	}
}

func TestParseState_CanonicalAndLegacy(t *testing.T) {
	m := StatePayload{EntityKey: "sensor.power", EntityID: "uuid-2", State: "1234.5"}.Map(nil)
	st, ok := ParseState(m)
	if !ok || st.EntityKey != "sensor.power" || st.State != "1234.5" {
		t.Fatalf("canonical state parse = %+v ok=%v", st, ok)
	}
	// Modbus/KNX legacy shape: {entity_id: <key>, new_state: <value>}.
	st, ok = ParseState(map[string]any{"entity_id": "sensor.modbus_power", "new_state": 42.0})
	if !ok || st.EntityKey != "sensor.modbus_power" || st.State != "42" {
		t.Fatalf("legacy state parse = %+v ok=%v", st, ok)
	}
	st, ok = ParseState(map[string]any{"entity_id": "switch.knx", "new_state": true})
	if !ok || st.State != "on" {
		t.Fatalf("legacy bool state parse = %+v ok=%v", st, ok)
	}
	if _, ok := ParseState(map[string]any{"entity_id": "uuid-only", "state": "on"}); ok {
		t.Fatal("state without entity key must not parse")
	}
}
