package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/application/presence"
)

// VacationRepository handles SQLite persistence for presence simulation actions and vacation mode state.
type VacationRepository struct {
	db *sql.DB
}

// NewVacationRepository creates a new SQLite VacationRepository.
func NewVacationRepository(db *sql.DB) *VacationRepository {
	return &VacationRepository{db: db}
}

// GetConfig returns the vacation mode configuration from SQLite.
func (r *VacationRepository) GetConfig(ctx context.Context) (bool, int, error) {
	query := `SELECT enabled, jitter_minutes FROM vacation_config WHERE id = 'default';`
	row := r.db.QueryRowContext(ctx, query)

	var (
		enabledInt int
		jitter     int
	)
	if err := row.Scan(&enabledInt, &jitter); err != nil {
		if err == sql.ErrNoRows {
			return false, 15, nil
		}
		return false, 15, err
	}
	return enabledInt == 1, jitter, nil
}

// SetConfig updates vacation mode state and jitter settings in SQLite.
func (r *VacationRepository) SetConfig(ctx context.Context, enabled bool, jitterMinutes int) error {
	enabledInt := 0
	if enabled {
		enabledInt = 1
	}
	if jitterMinutes <= 0 {
		jitterMinutes = 15
	}

	query := `
		INSERT INTO vacation_config (id, enabled, jitter_minutes, updated_at)
		VALUES ('default', ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			enabled = excluded.enabled,
			jitter_minutes = excluded.jitter_minutes,
			updated_at = excluded.updated_at;
	`
	_, err := r.db.ExecContext(ctx, query, enabledInt, jitterMinutes, time.Now().UTC().Format(time.RFC3339))
	return err
}

// SaveAction stores a simulated vacation habit and its last successful execution checkpoint.
func (r *VacationRepository) SaveAction(ctx context.Context, act presence.SimulatedAction) error {
	act.ID = strings.TrimSpace(act.ID)
	act.EntityID = strings.TrimSpace(act.EntityID)
	act.Command = strings.ToLower(strings.TrimSpace(act.Command))
	if err := presence.ValidateSimulatedAction(act); err != nil {
		return err
	}
	payloadJSON, err := json.Marshal(struct {
		JitterMin    int            `json:"jitter_min"`
		DaysOfWeek   []time.Weekday `json:"days_of_week,omitempty"`
		LastExecuted time.Time      `json:"last_executed,omitempty"`
	}{
		JitterMin: act.JitterMin, DaysOfWeek: act.DaysOfWeek, LastExecuted: act.LastExecuted,
	})
	if err != nil {
		return fmt.Errorf("vacation: encode action checkpoint: %w", err)
	}

	dayOfWeek := -1
	if len(act.DaysOfWeek) == 1 {
		dayOfWeek = int(act.DaysOfWeek[0])
	}
	timeOfDay := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC).
		Add(time.Duration(act.TimeOfDaySec) * time.Second).Format("15:04:05")
	query := `
		INSERT INTO vacation_actions (id, entity_id, command, time_of_day, day_of_week, payload_json, enabled)
		VALUES (?, ?, ?, ?, ?, ?, 1)
		ON CONFLICT(id) DO UPDATE SET
			entity_id = excluded.entity_id,
			command = excluded.command,
			time_of_day = excluded.time_of_day,
			day_of_week = excluded.day_of_week,
			payload_json = excluded.payload_json,
			enabled = 1;
	`
	_, err = r.db.ExecContext(ctx, query, act.ID, act.EntityID, act.Command, timeOfDay, dayOfWeek, string(payloadJSON))
	return err
}

// ListActions returns all enabled simulated vacation habits, including their retry checkpoint.
func (r *VacationRepository) ListActions(ctx context.Context) ([]presence.SimulatedAction, error) {
	query := `SELECT id, entity_id, command, time_of_day, day_of_week, payload_json
		FROM vacation_actions WHERE enabled = 1 ORDER BY time_of_day, id;`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	actions := make([]presence.SimulatedAction, 0)
	for rows.Next() {
		var (
			act        presence.SimulatedAction
			timeStr    string
			dayOfWeek  int
			payloadStr string
		)
		if err := rows.Scan(&act.ID, &act.EntityID, &act.Command, &timeStr, &dayOfWeek, &payloadStr); err != nil {
			return nil, err
		}
		parsedTime, parseErr := time.Parse("15:04:05", timeStr)
		if parseErr != nil {
			parsedTime, parseErr = time.Parse("15:04", timeStr) // compatibility with earlier records
		}
		if parseErr != nil {
			return nil, fmt.Errorf("vacation: invalid stored time %q for action %s: %w", timeStr, act.ID, parseErr)
		}
		act.TimeOfDaySec = parsedTime.Hour()*3600 + parsedTime.Minute()*60 + parsedTime.Second()
		act.JitterMin = 15 // legacy default
		var payload struct {
			JitterMin    *int           `json:"jitter_min"`
			DaysOfWeek   []time.Weekday `json:"days_of_week"`
			LastExecuted time.Time      `json:"last_executed"`
		}
		if payloadStr != "" {
			if err := json.Unmarshal([]byte(payloadStr), &payload); err != nil {
				return nil, fmt.Errorf("vacation: decode stored action %s: %w", act.ID, err)
			}
		}
		if payload.JitterMin != nil {
			act.JitterMin = *payload.JitterMin
		}
		act.DaysOfWeek = payload.DaysOfWeek
		if len(act.DaysOfWeek) == 0 && dayOfWeek >= 0 {
			act.DaysOfWeek = []time.Weekday{time.Weekday(dayOfWeek)}
		}
		act.LastExecuted = payload.LastExecuted
		if err := presence.ValidateSimulatedAction(act); err != nil {
			return nil, fmt.Errorf("vacation: invalid stored action %s: %w", act.ID, err)
		}
		actions = append(actions, act)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return actions, nil
}

// DeleteAction disables a stored routine so it cannot be replayed after restart.
func (r *VacationRepository) DeleteAction(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("vacation: action id is required")
	}
	result, err := r.db.ExecContext(ctx, `DELETE FROM vacation_actions WHERE id = ?;`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// CommuteRepository handles SQLite persistence for real-time user commute locations and ETA.
type CommuteRepository struct {
	db *sql.DB
}

// NewCommuteRepository creates a new SQLite CommuteRepository.
func NewCommuteRepository(db *sql.DB) *CommuteRepository {
	return &CommuteRepository{db: db}
}

// SaveLocation records the user's latest GPS transit telemetry in SQLite.
func (r *CommuteRepository) SaveLocation(ctx context.Context, status presence.CommuteStatus) error {
	approachingInt := 0
	if status.IsApproaching {
		approachingInt = 1
	}

	query := `
		INSERT INTO commute_user_locations (
			user_id, latitude, longitude, speed_kmh, distance_km, eta_minutes, is_heading_home, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			latitude = excluded.latitude,
			longitude = excluded.longitude,
			speed_kmh = excluded.speed_kmh,
			distance_km = excluded.distance_km,
			eta_minutes = excluded.eta_minutes,
			is_heading_home = excluded.is_heading_home,
			updated_at = excluded.updated_at;
	`
	_, err := r.db.ExecContext(ctx, query,
		status.UserID, status.CurrentLat, status.CurrentLon, status.EstimatedSpeedKmh,
		status.DistanceMeters/1000.0, status.MinutesToHome, approachingInt,
		status.LastUpdate.Format(time.RFC3339),
	)
	return err
}

// GetLocation retrieves the latest recorded commute status for a user.
func (r *CommuteRepository) GetLocation(ctx context.Context, userID string) (*presence.CommuteStatus, error) {
	query := `
		SELECT user_id, latitude, longitude, speed_kmh, distance_km, eta_minutes, is_heading_home, updated_at
		FROM commute_user_locations
		WHERE user_id = ?;
	`
	row := r.db.QueryRowContext(ctx, query, userID)

	var (
		st             presence.CommuteStatus
		distKm         float64
		approachingInt int
		updatedStr     string
	)
	if err := row.Scan(
		&st.UserID, &st.CurrentLat, &st.CurrentLon, &st.EstimatedSpeedKmh,
		&distKm, &st.MinutesToHome, &approachingInt, &updatedStr,
	); err != nil {
		return nil, err
	}

	st.DistanceMeters = distKm * 1000.0
	st.IsApproaching = approachingInt == 1
	if t, err := time.Parse(time.RFC3339, updatedStr); err == nil {
		st.LastUpdate = t
	}
	return &st, nil
}
