package tuya_local

import (
	"errors"
	"fmt"
	"math"
)

var (
	ErrInvalidTelemetryMapping = errors.New("tuya_local: invalid telemetry mapping")
	ErrTelemetryMappingDeviceNotFound = errors.New("tuya_local: device is not configured for local control")
)

// NumericDPSMapping converts a raw numeric Tuya datapoint to a canonical value:
// canonical = raw * multiplier + offset. No expression or code is evaluated.
type NumericDPSMapping struct {
	DPS int `json:"dp"`
	Multiplier float64 `json:"multiplier"`
	Offset float64 `json:"offset"`
}

// TelemetryMapping maps Tuya DPS values to Domus climate measurements in Celsius
// and relative humidity percent.
type TelemetryMapping struct {
	Temperature *NumericDPSMapping `json:"temperature,omitempty"`
	Humidity *NumericDPSMapping `json:"humidity,omitempty"`
	TargetTemperature *NumericDPSMapping `json:"target_temperature,omitempty"`
}

func (m TelemetryMapping) Validate() error {
	seen := make(map[int]string, 3)
	for metric, mapping := range map[string]*NumericDPSMapping{
		"temperature": m.Temperature,
		"humidity": m.Humidity,
		"target_temperature": m.TargetTemperature,
	} {
		if mapping == nil { continue }
		if mapping.DPS < 1 || mapping.DPS > 255 ||
			math.IsNaN(mapping.Multiplier) || math.IsInf(mapping.Multiplier, 0) ||
			math.Abs(mapping.Multiplier) < 0.000001 || math.Abs(mapping.Multiplier) > 10000 ||
			math.IsNaN(mapping.Offset) || math.IsInf(mapping.Offset, 0) ||
			math.Abs(mapping.Offset) > 10000 {
			return fmt.Errorf("%w: %s requires dp 1..255 and finite, bounded coefficients", ErrInvalidTelemetryMapping, metric)
		}
		if previous, exists := seen[mapping.DPS]; exists {
			return fmt.Errorf("%w: DPS %d is assigned to both %s and %s", ErrInvalidTelemetryMapping, mapping.DPS, previous, metric)
		}
		seen[mapping.DPS] = metric
	}
	return nil
}

func (m TelemetryMapping) Empty() bool {
	return m.Temperature == nil && m.Humidity == nil && m.TargetTemperature == nil
}

// applyTelemetryMapping is deliberately applied after DPS attributes have been
// merged, so a sensor that publishes partial DPS frames still produces a complete
// and consistently transformed climate reading.
func applyTelemetryMapping(attributes map[string]any, mapping *TelemetryMapping) {
	if attributes == nil || mapping == nil || mapping.Validate() != nil { return }
	apply := func(mapping *NumericDPSMapping, attribute string, minimum, maximum float64) bool {
		if mapping == nil { return false }
		raw, ok := toFloat(attributes[fmt.Sprintf("dp_%d", mapping.DPS)])
		if !ok || math.IsNaN(raw) || math.IsInf(raw, 0) { return false }
		value := raw*mapping.Multiplier + mapping.Offset
		if math.IsNaN(value) || math.IsInf(value, 0) || value < minimum || value > maximum {
			return false
		}
		attributes[attribute] = value
		return true
	}
	temperatureMapped := apply(mapping.Temperature, "current_temperature", -50, 70)
	targetMapped := apply(mapping.TargetTemperature, "target_temperature", -50, 70)
	if temperatureMapped || targetMapped {
		attributes["unit_of_measurement"] = "°C"
		if _, ok := attributes["device_class"]; !ok { attributes["device_class"] = "temperature" }
	}
	if apply(mapping.Humidity, "current_humidity", 0, 100) {
		if _, ok := attributes["unit_of_measurement"]; !ok { attributes["unit_of_measurement"] = "%" }
		attributes["tuya_sensor_kind"] = "temperature_humidity"
		attributes["tuya_climate_source"] = true
	}
	if mapping.Temperature != nil && mapping.Humidity == nil {
		attributes["tuya_sensor_kind"] = "temperature"
		attributes["tuya_climate_source"] = true
	}
	if mapping.Humidity != nil && mapping.Temperature == nil {
		attributes["device_class"] = "humidity"
		attributes["unit_of_measurement"] = "%"
		attributes["tuya_sensor_kind"] = "humidity"
		attributes["tuya_climate_source"] = true
	}
}
