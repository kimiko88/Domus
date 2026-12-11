package energy

import (
	"context"
	"time"
)

// UtilityMeterReading is an immutable cumulative-meter sample with the consumption
// delta and cost calculated against the previous recorded sample.
type UtilityMeterReading struct {
	ID                string    `json:"id"`
	MeterID           string    `json:"meter_id"`
	Reading           float64   `json:"reading"`
	ConsumptionDelta  float64   `json:"consumption_delta"`
	CostEUR           float64   `json:"cost_eur"`
	Unit              string    `json:"unit"`
	RecordedAt        time.Time `json:"recorded_at"`
	ResetDetected     bool      `json:"reset_detected"`
}

// UtilityMeterReadingRepository persists historical cumulative-meter samples.
type UtilityMeterReadingRepository interface {
	Record(ctx context.Context, meterID string, reading float64, recordedAt time.Time) (*UtilityMeterReading, error)
	List(ctx context.Context, meterID string, limit int) ([]*UtilityMeterReading, error)
}
