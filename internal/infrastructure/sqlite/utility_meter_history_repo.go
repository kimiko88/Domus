// Package sqlite persists time-series samples for cumulative household utility meters.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	domenergy "github.com/domus-hub/domus/internal/domain/energy"
	"github.com/google/uuid"
)

var _ domenergy.UtilityMeterReadingRepository = (*UtilityMeterReadingRepository)(nil)

type UtilityMeterReadingRepository struct {
	db *sql.DB
}

func NewUtilityMeterReadingRepository(db *sql.DB) *UtilityMeterReadingRepository {
	return &UtilityMeterReadingRepository{db: db}
}

// Record stores a cumulative reading and calculates only the positive delta since
// the previous sample. A decreasing counter is recorded as a reset, never as
// negative consumption or a fictitious credit.
func (r *UtilityMeterReadingRepository) Record(ctx context.Context, meterID string, reading float64, recordedAt time.Time) (*domenergy.UtilityMeterReading, error) {
	if strings.TrimSpace(meterID) == "" || math.IsNaN(reading) || math.IsInf(reading, 0) || reading < 0 {
		return nil, domenergy.ErrInvalidMeterReading
	}
	if recordedAt.IsZero() {
		recordedAt = time.Now().UTC()
	}
	recordedAt = recordedAt.UTC()
	if recordedAt.After(time.Now().UTC().Add(5 * time.Minute)) {
		return nil, domenergy.ErrMeterReadingFuture
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("sqlite: begin meter reading: %w", err)
	}
	defer tx.Rollback()

	var unit string
	var unitPrice, configuredReading float64
	if err := tx.QueryRowContext(ctx, `
		SELECT unit,cost_per_unit,current_reading FROM energy_utility_meters WHERE id=?
	`, meterID).Scan(&unit, &unitPrice, &configuredReading); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domenergy.ErrMeterNotFound
		}
		return nil, fmt.Errorf("sqlite: read utility meter configuration: %w", err)
	}

	if math.IsNaN(unitPrice) || math.IsInf(unitPrice, 0) || unitPrice < 0 {
		return nil, domenergy.ErrInvalidMeterCost
	}

	previous := configuredReading
	var latest float64
	var latestRecordedAt string
	err = tx.QueryRowContext(ctx, `
		SELECT reading, recorded_at FROM energy_utility_meter_readings
		WHERE meter_id=? ORDER BY recorded_at DESC, rowid DESC LIMIT 1
	`, meterID).Scan(&latest, &latestRecordedAt)
	if err == nil {
		previous = latest
		latestTime, parseErr := time.Parse(time.RFC3339Nano, latestRecordedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("sqlite: parse previous meter sample timestamp: %w", parseErr)
		}
		if recordedAt.Before(latestTime) {
			return nil, domenergy.ErrMeterReadingOutOfOrder
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("sqlite: read previous meter sample: %w", err)
	}

	delta := reading - previous
	reset := delta < 0
	if reset {
		delta = 0
	}
	cost := delta * unitPrice
	if math.IsNaN(cost) || math.IsInf(cost, 0) {
		return nil, errors.New("utility meter reading: calculated cost is outside the supported numeric range")
	}

	sample := &domenergy.UtilityMeterReading{
		ID: uuid.NewString(), MeterID: meterID, Reading: reading,
		ConsumptionDelta: delta, CostEUR: cost, Unit: unit,
		RecordedAt: recordedAt, ResetDetected: reset,
	}
	resetFlag := 0
	if reset {
		resetFlag = 1
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO energy_utility_meter_readings
			(id,meter_id,reading,consumption_delta,cost_eur,unit,recorded_at,reset_detected,created_at)
		VALUES (?,?,?,?,?,?,?,?,?)
	`, sample.ID, sample.MeterID, sample.Reading, sample.ConsumptionDelta,
		sample.CostEUR, sample.Unit, sample.RecordedAt.Format("2006-01-02T15:04:05.000000000Z07:00"),
		resetFlag, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, fmt.Errorf("sqlite: insert meter reading: %w", err)
	}

	if reset {
		_, err = tx.ExecContext(ctx, `
			UPDATE energy_utility_meters SET current_reading=?,last_reset=?,updated_at=? WHERE id=?
		`, reading, recordedAt.Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano), meterID)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE energy_utility_meters SET current_reading=?,updated_at=? WHERE id=?
		`, reading, time.Now().UTC().Format(time.RFC3339Nano), meterID)
	}
	if err != nil {
		return nil, fmt.Errorf("sqlite: update current utility reading: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite: commit meter reading: %w", err)
	}
	return sample, nil
}

func (r *UtilityMeterReadingRepository) List(ctx context.Context, meterID string, limit int) ([]*domenergy.UtilityMeterReading, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id,meter_id,reading,consumption_delta,cost_eur,unit,recorded_at,reset_detected
		FROM energy_utility_meter_readings WHERE meter_id=?
		ORDER BY recorded_at DESC, rowid DESC LIMIT ?
	`, meterID, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list meter readings: %w", err)
	}
	defer rows.Close()

	result := make([]*domenergy.UtilityMeterReading, 0)
	for rows.Next() {
		var sample domenergy.UtilityMeterReading
		var recorded string
		var reset int
		if err := rows.Scan(&sample.ID, &sample.MeterID, &sample.Reading, &sample.ConsumptionDelta,
			&sample.CostEUR, &sample.Unit, &recorded, &reset); err != nil {
			return nil, fmt.Errorf("sqlite: scan meter reading: %w", err)
		}
		sample.RecordedAt, _ = time.Parse(time.RFC3339Nano, recorded)
		if sample.RecordedAt.IsZero() {
			sample.RecordedAt, _ = time.Parse(time.RFC3339, recorded)
		}
		sample.ResetDetected = reset == 1
		result = append(result, &sample)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
