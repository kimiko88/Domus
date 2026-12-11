package tuya_local

import (
	"math"
	"testing"
)

func TestTelemetryMappingConvertsRawDPSBeforePersistence(t *testing.T) {
	attributes := map[string]any{"dp_1": 68.0, "dp_2": 451.0, "dp_3": 215.0}
	mapping := &TelemetryMapping{
		Temperature: &NumericDPSMapping{DPS: 1, Multiplier: 5.0 / 9.0, Offset: -32.0 * 5.0 / 9.0},
		Humidity: &NumericDPSMapping{DPS: 2, Multiplier: 0.1, Offset: 0},
		TargetTemperature: &NumericDPSMapping{DPS: 3, Multiplier: 0.1, Offset: 0},
	}
	if err := mapping.Validate(); err != nil { t.Fatalf("valid mapping rejected: %v", err) }
	applyTelemetryMapping(attributes, mapping)
	if got := attributes["current_temperature"]; got != 20.0 { t.Fatalf("Fahrenheit conversion = %v, want 20°C", got) }
	if got := attributes["current_humidity"]; got != 45.1 { t.Fatalf("humidity conversion = %v, want 45.1%%", got) }
	if got := attributes["target_temperature"]; got != 21.5 { t.Fatalf("setpoint conversion = %v, want 21.5°C", got) }
	if attributes["dp_1"] != 68.0 || attributes["dp_2"] != 451.0 {
		t.Fatalf("raw DPS values must remain available for diagnostics: %#v", attributes)
	}
	if attributes["unit_of_measurement"] != "°C" { t.Fatalf("temperature unit = %v", attributes["unit_of_measurement"]) }
}

func TestTelemetryMappingRejectsUnsafeOrAmbiguousRules(t *testing.T) {
	invalid := []TelemetryMapping{
		{Temperature: &NumericDPSMapping{DPS: 0, Multiplier: 0.1}},
		{Temperature: &NumericDPSMapping{DPS: 1, Multiplier: math.NaN()}},
		{Temperature: &NumericDPSMapping{DPS: 1, Multiplier: math.Inf(1)}},
		{Temperature: &NumericDPSMapping{DPS: 1, Multiplier: 0}},
		{Temperature: &NumericDPSMapping{DPS: 1, Multiplier: 1, Offset: math.Inf(-1)}},
		{Temperature: &NumericDPSMapping{DPS: 1, Multiplier: 1}, Humidity: &NumericDPSMapping{DPS: 1, Multiplier: 1}},
	}
	for i, mapping := range invalid {
		if err := mapping.Validate(); err == nil { t.Errorf("mapping %d should be rejected", i) }
	}
}

func TestTelemetryMappingKeepsPreviousReadingWhenTransformedValueIsImplausible(t *testing.T) {
	attributes := map[string]any{"dp_1": 999999.0, "current_temperature": 21.5}
	mapping := &TelemetryMapping{Temperature: &NumericDPSMapping{DPS: 1, Multiplier: 1, Offset: 0}}
	applyTelemetryMapping(attributes, mapping)
	if attributes["current_temperature"] != 21.5 {
		t.Fatalf("implausible conversion must not overwrite the last valid value: %#v", attributes)
	}
}
