package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	domain "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/google/uuid"
)

type MedicineRegimenRepository struct {
	db *sql.DB
}

func NewMedicineRegimenRepository(db *sql.DB) *MedicineRegimenRepository {
	return &MedicineRegimenRepository{db: db}
}

func (r *MedicineRegimenRepository) CreateRegimen(ctx context.Context, item *domain.Regimen) error {
	if item.ID == "" { item.ID = "mreg_" + uuid.NewString() }
	now := time.Now().UTC()
	item.CreatedAt = now
	item.UpdatedAt = now
	schedule, err := json.Marshal(item.Schedule)
	if err != nil { return fmt.Errorf("sqlite: encode medicine regimen schedule: %w", err) }
	active := 0
	if item.Active { active = 1 }
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO medicine_regimens (
			id, medicine_id, patient_user_id, created_by_user_id, starts_on, ends_on,
			dose_amount, dose_unit, schedule_json, notes, delivery_scope, timezone,
			active, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.MedicineID, item.PatientUserID, item.CreatedByUserID, item.StartsOn, item.EndsOn,
		item.DoseAmount, string(item.DoseUnit), string(schedule), item.Notes, string(item.DeliveryScope),
		item.Timezone, active, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil { return fmt.Errorf("sqlite: insert medicine regimen: %w", err) }
	return nil
}

func regimenSelect() string {
	return `SELECT r.id, r.medicine_id, COALESCE(m.name, ''), r.patient_user_id,
		COALESCE(u.username, ''), r.created_by_user_id, r.starts_on, r.ends_on,
		r.dose_amount, r.dose_unit, r.schedule_json, r.notes, r.delivery_scope,
		r.timezone, r.active, r.created_at, r.updated_at
		FROM medicine_regimens r
		LEFT JOIN medicines m ON m.id = r.medicine_id
		LEFT JOIN users u ON u.id = r.patient_user_id`
}

type medicineRegimenRowScanner interface { Scan(dest ...any) error }

func scanRegimen(row medicineRegimenRowScanner) (*domain.Regimen, error) {
	var (
		item domain.Regimen
		ends sql.NullString
		scheduleJSON string
		active int
		createdAt, updatedAt string
	)
	if err := row.Scan(
		&item.ID, &item.MedicineID, &item.MedicineName, &item.PatientUserID,
		&item.PatientUsername, &item.CreatedByUserID, &item.StartsOn, &ends,
		&item.DoseAmount, &item.DoseUnit, &scheduleJSON, &item.Notes, &item.DeliveryScope,
		&item.Timezone, &active, &createdAt, &updatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) { return nil, domain.ErrRegimenNotFound }
		return nil, fmt.Errorf("sqlite: scan medicine regimen: %w", err)
	}
	if ends.Valid { item.EndsOn = &ends.String }
	if err := json.Unmarshal([]byte(scheduleJSON), &item.Schedule); err != nil {
		return nil, fmt.Errorf("sqlite: decode medicine regimen schedule: %w", err)
	}
	item.Active = active == 1
	createdAtTime, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil { return nil, fmt.Errorf("sqlite: invalid medicine regimen created_at: %w", err) }
	updatedAtTime, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil { return nil, fmt.Errorf("sqlite: invalid medicine regimen updated_at: %w", err) }
	item.CreatedAt = createdAtTime
	item.UpdatedAt = updatedAtTime
	return &item, nil
}

func (r *MedicineRegimenRepository) GetRegimen(ctx context.Context, id string) (*domain.Regimen, error) {
	return scanRegimen(r.db.QueryRowContext(ctx, regimenSelect()+` WHERE r.id = ?`, id))
}

func (r *MedicineRegimenRepository) ListRegimens(ctx context.Context) ([]*domain.Regimen, error) {
	rows, err := r.db.QueryContext(ctx, regimenSelect()+` ORDER BY r.active DESC, r.starts_on DESC, r.created_at DESC`)
	if err != nil { return nil, fmt.Errorf("sqlite: list medicine regimens: %w", err) }
	defer rows.Close()
	items := make([]*domain.Regimen, 0)
	for rows.Next() {
		item, scanErr := scanRegimen(rows)
		if scanErr != nil { return nil, scanErr }
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *MedicineRegimenRepository) SetRegimenActive(ctx context.Context, id string, active bool) error {
	value := 0
	if active { value = 1 }
	result, err := r.db.ExecContext(ctx, `UPDATE medicine_regimens SET active = ?, updated_at = ? WHERE id = ?`,
		value, time.Now().UTC().Format(time.RFC3339Nano), id)
	if err != nil { return err }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return domain.ErrRegimenNotFound }
	return nil
}

func (r *MedicineRegimenRepository) DeleteRegimen(ctx context.Context, id string) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM medicine_regimens WHERE id = ?`, id)
	if err != nil { return err }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return domain.ErrRegimenNotFound }
	return nil
}

func intakeSelect() string {
	return `SELECT i.id, COALESCE(i.regimen_id, ''), COALESCE(i.medicine_id, ''),
		COALESCE(i.medicine_name, m.name, ''), COALESCE(i.patient_user_id, ''),
		COALESCE(i.patient_username, u.username, ''), i.due_at, i.delivery_scope, i.status,
		i.amount, i.unit, COALESCE(i.confirmed_by_user_id, ''),
		COALESCE(i.confirmed_by_username, confirmer.username, ''), i.confirmed_at,
		i.notes, i.created_at
		FROM medicine_intakes i
		LEFT JOIN medicines m ON m.id = i.medicine_id
		LEFT JOIN users u ON u.id = i.patient_user_id
		LEFT JOIN users confirmer ON confirmer.id = i.confirmed_by_user_id`
}

func scanIntake(row medicineRegimenRowScanner) (*domain.Intake, error) {
	var (
		item domain.Intake
		dueAt, createdAt string
		confirmedAt sql.NullString
	)
	if err := row.Scan(
		&item.ID, &item.RegimenID, &item.MedicineID, &item.MedicineName,
		&item.PatientUserID, &item.PatientUsername, &dueAt, &item.DeliveryScope, &item.Status,
		&item.Amount, &item.Unit, &item.ConfirmedByUserID,
		&item.ConfirmedByUsername, &confirmedAt, &item.Notes, &createdAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) { return nil, domain.ErrIntakeNotFound }
		return nil, fmt.Errorf("sqlite: scan medicine intake: %w", err)
	}
	dueAtTime, err := time.Parse(time.RFC3339Nano, dueAt)
	if err != nil { return nil, fmt.Errorf("sqlite: invalid medicine intake due_at: %w", err) }
	createdAtTime, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil { return nil, fmt.Errorf("sqlite: invalid medicine intake created_at: %w", err) }
	item.DueAt = dueAtTime
	item.CreatedAt = createdAtTime
	if confirmedAt.Valid {
		parsed, parseErr := time.Parse(time.RFC3339Nano, confirmedAt.String)
		if parseErr != nil { return nil, fmt.Errorf("sqlite: invalid medicine intake confirmed_at: %w", parseErr) }
		item.ConfirmedAt = &parsed
	}
	return &item, nil
}

func (r *MedicineRegimenRepository) CreateOrGetIntake(ctx context.Context, item *domain.Intake) (*domain.Intake, error) {
	if item.ID == "" { item.ID = "mintake_" + uuid.NewString() }
	now := time.Now().UTC()
	if item.Status == "" { item.Status = domain.IntakePending }
	_, err := r.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO medicine_intakes (
			id, regimen_id, medicine_id, medicine_name, patient_user_id, patient_username,
			due_at, delivery_scope, status, amount, unit, notes, created_at
		) SELECT ?, r.id, r.medicine_id, COALESCE(m.name, ''), r.patient_user_id,
			COALESCE(u.username, ''), ?, r.delivery_scope, 'pending', r.dose_amount, r.dose_unit,
			r.notes, ?
		FROM medicine_regimens r
		LEFT JOIN medicines m ON m.id = r.medicine_id
		LEFT JOIN users u ON u.id = r.patient_user_id
		WHERE r.id = ? AND r.active = 1`,
		item.ID, item.DueAt.UTC().Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), item.RegimenID,
	)
	if err != nil { return nil, fmt.Errorf("sqlite: create medicine intake: %w", err) }
	return scanIntake(r.db.QueryRowContext(ctx, intakeSelect()+` WHERE i.regimen_id = ? AND i.due_at = ?`,
		item.RegimenID, item.DueAt.UTC().Format(time.RFC3339Nano)))
}

func (r *MedicineRegimenRepository) ListIntakes(ctx context.Context, limit int) ([]*domain.Intake, error) {
	if limit <= 0 { limit = 100 }
	if limit > 500 { limit = 500 }
	rows, err := r.db.QueryContext(ctx, intakeSelect()+` ORDER BY i.due_at DESC LIMIT ?`, limit)
	if err != nil { return nil, fmt.Errorf("sqlite: list medicine intakes: %w", err) }
	defer rows.Close()
	items := make([]*domain.Intake, 0)
	for rows.Next() {
		item, scanErr := scanIntake(rows)
		if scanErr != nil { return nil, scanErr }
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *MedicineRegimenRepository) GetIntake(ctx context.Context, id string) (*domain.Intake, error) {
	return scanIntake(r.db.QueryRowContext(ctx, intakeSelect()+` WHERE i.id = ?`, id))
}

// ConfirmIntake commits the status change and inventory decrement atomically.
// The patient identity is checked again inside the repository to prevent a
// household notification recipient from confirming another person's dose.
func (r *MedicineRegimenRepository) ConfirmIntake(ctx context.Context, id, actorUserID string, status domain.IntakeStatus, notes string) (*domain.Intake, error) {
	if status != domain.IntakeTaken && status != domain.IntakeNotTaken { return nil, domain.ErrInvalidRegimen }
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return nil, err }
	defer func() { _ = tx.Rollback() }()

	var currentStatus, patientID, medicineID string
	var amount float64
	err = tx.QueryRowContext(ctx, `SELECT status, COALESCE(patient_user_id, ''), COALESCE(medicine_id, ''), amount FROM medicine_intakes WHERE id = ?`, id).
		Scan(&currentStatus, &patientID, &medicineID, &amount)
	if errors.Is(err, sql.ErrNoRows) { return nil, domain.ErrIntakeNotFound }
	if err != nil { return nil, err }
	if patientID == "" || patientID != actorUserID { return nil, domain.ErrIntakeForbidden }
	if currentStatus != string(domain.IntakePending) { return nil, domain.ErrIntakeAlreadyResolved }

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if status == domain.IntakeTaken && medicineID != "" {
		result, updateErr := tx.ExecContext(ctx, `
			UPDATE medicines
			SET quantity = CASE WHEN quantity >= ? THEN quantity - ? ELSE 0 END,
			    updated_at = ?
			WHERE id = ?`, amount, amount, now, medicineID)
		if updateErr != nil { return nil, updateErr }
		affected, rowsErr := result.RowsAffected()
		if rowsErr != nil { return nil, rowsErr }
		if affected == 0 { return nil, domain.ErrMedicineNotFound }
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE medicine_intakes
		SET status = ?, confirmed_by_user_id = ?,
		    confirmed_by_username = COALESCE((SELECT username FROM users WHERE id = ?), ''),
		    confirmed_at = ?, notes = CASE WHEN ? = '' THEN notes ELSE ? END
		WHERE id = ? AND status = 'pending'`,
		string(status), actorUserID, actorUserID, now, notes, notes, id)
	if err != nil { return nil, err }
	affected, err := result.RowsAffected()
	if err != nil { return nil, err }
	if affected != 1 { return nil, domain.ErrIntakeAlreadyResolved }
	if err := tx.Commit(); err != nil { return nil, err }
	return r.GetIntake(ctx, id)
}
