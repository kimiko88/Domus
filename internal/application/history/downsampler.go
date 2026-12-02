// Package history provides telemetry recording, retention cleanup, and downsampling.
package history

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// DownsampleSummary reports how many hourly buckets were aggregated and raw records purged.
type DownsampleSummary struct {
	BucketsCreated  int64 `json:"buckets_created"`
	RawPointsPurged int64 `json:"raw_points_purged"`
}

// Downsampler aggregates historical high-frequency telemetry into hourly summary buckets.
type Downsampler struct {
	db *sql.DB
}

type downsampleBucket struct {
	entityID string
	hour     string
	average  float64
	minimum  float64
	maximum  float64
	count    int64
}

// NewDownsampler constructs a new Downsampler.
func NewDownsampler(db *sql.DB) *Downsampler {
	return &Downsampler{db: db}
}

// DownsampleOlderThan aggregates only finite, strictly numeric states that can be
// represented in hourly_telemetry. Categorical and malformed states remain in
// state_history because there is no equivalent durable categorical aggregate.
func (d *Downsampler) DownsampleOlderThan(ctx context.Context, cutoff time.Time) (*DownsampleSummary, error) {
	cutoffStr := cutoff.UTC().Format(time.RFC3339)
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("history: failed to start downsampling tx: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, entity_id, state, recorded_at
		FROM state_history
		WHERE recorded_at < ?
		ORDER BY id ASC
	`, cutoffStr)
	if err != nil {
		return nil, fmt.Errorf("history: failed to read old history for downsampling: %w", err)
	}

	buckets := make(map[string]*downsampleBucket)
	purgeIDs := make([]int64, 0)
	for rows.Next() {
		var id int64
		var entityID, state, recordedAt string
		if err := rows.Scan(&id, &entityID, &state, &recordedAt); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("history: failed to scan old state history: %w", err)
		}

		value, parseErr := strconv.ParseFloat(strings.TrimSpace(state), 64)
		if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		// Parse the exact RFC3339 representation emitted by HistoryRepository.
		// Unknown legacy formats are deliberately retained rather than deleted.
		recorded, parseErr := time.Parse(time.RFC3339, recordedAt)
		if parseErr != nil {
			continue
		}

		hour := recorded.UTC().Truncate(time.Hour).Format("2006-01-02T15:00:00Z")
		key := entityID + "\x00" + hour
		bucket := buckets[key]
		if bucket == nil {
			bucket = &downsampleBucket{
				entityID: entityID,
				hour:     hour,
				average:  value,
				minimum:  value,
				maximum:  value,
				count:    1,
			}
			buckets[key] = bucket
		} else {
			// A convex weighted update avoids the overflow risk of sum += value
			// for otherwise finite sensor readings.
			nextCount := bucket.count + 1
			oldWeight := float64(bucket.count) / float64(nextCount)
			newWeight := 1 / float64(nextCount)
			bucket.average = bucket.average*oldWeight + value*newWeight
			bucket.count = nextCount
			if value < bucket.minimum {
				bucket.minimum = value
			}
			if value > bucket.maximum {
				bucket.maximum = value
			}
		}
		purgeIDs = append(purgeIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("history: failed while reading old state history: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("history: failed to close old state history rows: %w", err)
	}

	// Persist each complete bucket in the same transaction as the subsequent
	// purge, so raw numeric rows are never removed before their aggregate exists.
	for _, bucket := range buckets {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO hourly_telemetry (entity_id, hour_bucket, val_avg, val_min, val_max, samples)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(entity_id, hour_bucket) DO UPDATE SET
				val_avg = hourly_telemetry.val_avg *
					(CAST(hourly_telemetry.samples AS REAL) /
					 CAST(hourly_telemetry.samples + excluded.samples AS REAL)) +
					excluded.val_avg *
					(CAST(excluded.samples AS REAL) /
					 CAST(hourly_telemetry.samples + excluded.samples AS REAL)),
				val_min = MIN(hourly_telemetry.val_min, excluded.val_min),
				val_max = MAX(hourly_telemetry.val_max, excluded.val_max),
				samples = hourly_telemetry.samples + excluded.samples
		`, bucket.entityID, bucket.hour, bucket.average, bucket.minimum, bucket.maximum, bucket.count)
		if err != nil {
			return nil, fmt.Errorf("history: failed to persist hourly bucket for %s at %s: %w", bucket.entityID, bucket.hour, err)
		}
	}

	// Delete only the exact rows represented by the persisted hourly buckets.
	// Keep chunks below SQLite's parameter limit.
	const deleteChunkSize = 400
	for start := 0; start < len(purgeIDs); start += deleteChunkSize {
		end := start + deleteChunkSize
		if end > len(purgeIDs) {
			end = len(purgeIDs)
		}
		placeholders := strings.TrimRight(strings.Repeat("?,", end-start), ",")
		args := make([]any, 0, end-start)
		for _, id := range purgeIDs[start:end] {
			args = append(args, id)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM state_history WHERE id IN ("+placeholders+")", args...); err != nil {
			return nil, fmt.Errorf("history: failed to purge aggregated state history: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("history: failed to commit downsampling tx: %w", err)
	}

	return &DownsampleSummary{
		BucketsCreated:  int64(len(buckets)),
		RawPointsPurged: int64(len(purgeIDs)),
	}, nil
}
