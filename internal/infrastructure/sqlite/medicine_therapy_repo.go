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

// MedicineTherapyRepository persists medication schedules and per-dose outcomes.
type MedicineTherapyRepository struct {
	db *sql.DB
}

func NewMedicineTherapyRepository(db *sql.DB) *MedicineTherapyRepository {
	return &MedicineTherapyRepository{db: db}
}

func (r *MedicineTherapyRepository) ListTherapies(ctx context.Context, medicineID string) ([]*domain.Therapy, error) {
	query := therapySelect + " WHERE (? = '' OR t.medicine_id = ?) ORDER BY t.active DESC, t.start_date DESC, t.created_at DESC"
	rows, err := r.db.QueryContext(ctx, query, medicineID, medicineID)
	if err != nil { return nil, fmt.Errorf("sqlite: list medicine therapies: %w", err) }
	defer rows.Close()
	result := make([]*domain.Therapy, 0)
	for rows.Next() {
		item, scanErr := scanMedicineTherapy(rows)
		if scanErr != nil { return nil, scanErr }
		result = append(result, item)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return result, nil
}

func (r *MedicineTherapyRepository) GetTherapy(ctx context.Context, id string) (*domain.Therapy, error) {
	item, err := scanMedicineTherapy(r.db.QueryRowContext(ctx, therapySelect+" WHERE t.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) { return nil, domain.ErrTherapyNotFound }
	return item, err
}

const therapySelect = `
	SELECT t.id, t.medicine_id, m.name, t.assigned_user_id, u.username, t.dose,
		t.dose_quantity, t.dose_unit, t.instructions, t.times_json, t.start_date, t.end_date, t.notify_family,
		t.active, t.created_by, t.created_at, t.updated_at
	FROM medicine_therapies t
	INNER JOIN medicines m ON m.id = t.medicine_id
	INNER JOIN users u ON u.id = t.assigned_user_id
`

type medicineTherapyScanner interface { Scan(...any) error }

func scanMedicineTherapy(row medicineTherapyScanner) (*domain.Therapy, error) {
	var item domain.Therapy
	var timesJSON string
	var doseUnit string
	var notifyFamily, active int
	var createdBy sql.NullString
	var createdAt, updatedAt string
	if err := row.Scan(
		&item.ID, &item.MedicineID, &item.MedicineName, &item.AssignedUserID, &item.AssignedName,
		&item.Dose, &item.DoseQuantity, &doseUnit, &item.Instructions, &timesJSON, &item.StartDate, &item.EndDate,
		&notifyFamily, &active, &createdBy, &createdAt, &updatedAt,
	); err != nil { return nil, err }
	if err := json.Unmarshal([]byte(timesJSON), &item.Times); err != nil {
		return nil, fmt.Errorf("sqlite: decode medicine therapy times: %w", err)
	}
	if item.Times == nil { item.Times = []string{} }
	item.DoseUnit = domain.Unit(doseUnit)
	item.NotifyFamily = notifyFamily == 1
	item.Active = active == 1
	item.CreatedBy = createdBy.String
	item.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	item.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	return &item, nil
}

func (r *MedicineTherapyRepository) SaveTherapy(ctx context.Context, item *domain.Therapy) error {
	if item == nil { return domain.ErrInvalidTherapy }
	if err := item.Validate(); err != nil { return err }
	if item.ID == "" { item.ID = "therapy_" + uuid.NewString() }
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() { item.CreatedAt = now }
	item.UpdatedAt = now
	timesJSON, err := json.Marshal(item.Times)
	if err != nil { return fmt.Errorf("sqlite: encode medicine therapy times: %w", err) }
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO medicine_therapies (
			id, medicine_id, assigned_user_id, dose, dose_quantity, dose_unit, instructions, times_json,
			start_date, end_date, notify_family, active, created_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			medicine_id = excluded.medicine_id,
			assigned_user_id = excluded.assigned_user_id,
			dose = excluded.dose,
			dose_quantity = excluded.dose_quantity,
			dose_unit = excluded.dose_unit,
			instructions = excluded.instructions,
			times_json = excluded.times_json,
			start_date = excluded.start_date,
			end_date = excluded.end_date,
			notify_family = excluded.notify_family,
			active = excluded.active,
			updated_at = excluded.updated_at
	`, item.ID, item.MedicineID, item.AssignedUserID, item.Dose, item.DoseQuantity, string(item.DoseUnit), item.Instructions, string(timesJSON),
		item.StartDate, item.EndDate, boolInt(item.NotifyFamily), boolInt(item.Active), item.CreatedBy,
		item.CreatedAt.Format(time.RFC3339), item.UpdatedAt.Format(time.RFC3339))
	if err != nil { return fmt.Errorf("sqlite: save medicine therapy: %w", err) }
	return nil
}

func (r *MedicineTherapyRepository) DeleteTherapy(ctx context.Context, id string) error {
	result, err := r.db.ExecContext(ctx, "DELETE FROM medicine_therapies WHERE id = ?", id)
	if err != nil { return fmt.Errorf("sqlite: delete medicine therapy: %w", err) }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return domain.ErrTherapyNotFound }
	return nil
}

func (r *MedicineTherapyRepository) ListActiveTherapies(ctx context.Context, date string) ([]*domain.Therapy, error) {
	rows, err := r.db.QueryContext(ctx, therapySelect+`
		WHERE t.active = 1 AND t.start_date <= ? AND t.end_date >= ?
		ORDER BY t.id
	`, date, date)
	if err != nil { return nil, fmt.Errorf("sqlite: list active medicine therapies: %w", err) }
	defer rows.Close()
	result := make([]*domain.Therapy, 0)
	for rows.Next() {
		item, scanErr := scanMedicineTherapy(rows)
		if scanErr != nil { return nil, scanErr }
		result = append(result, item)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return result, nil
}

func (r *MedicineTherapyRepository) CreateIntakeIfAbsent(ctx context.Context, therapyID, date, scheduledTime string) (*domain.TherapyIntake, bool, error) {
	id := "intake_" + uuid.NewString()
	now := time.Now().UTC()
	result, err := r.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO medicine_therapy_intakes (
			id, therapy_id, scheduled_date, scheduled_time, status, created_at
		) VALUES (?, ?, ?, ?, 'pending', ?)
	`, id, therapyID, date, scheduledTime, now.Format(time.RFC3339))
	if err != nil { return nil, false, fmt.Errorf("sqlite: create medicine intake: %w", err) }
	affected, err := result.RowsAffected()
	if err != nil { return nil, false, err }
	item, err := r.getIntakeBySchedule(ctx, therapyID, date, scheduledTime)
	return item, affected == 1, err
}

func (r *MedicineTherapyRepository) getIntakeBySchedule(ctx context.Context, therapyID, date, scheduledTime string) (*domain.TherapyIntake, error) {
	return scanMedicineIntake(r.db.QueryRowContext(ctx, intakeSelect+"\nWHERE therapy_id = ? AND scheduled_date = ? AND scheduled_time = ?",
		therapyID, date, scheduledTime))
}

const intakeSelect = `
	SELECT id, therapy_id, scheduled_date, scheduled_time, status,
		handled_by_user_id, handled_at, created_at
	FROM medicine_therapy_intakes
`

func scanMedicineIntake(row medicineTherapyScanner) (*domain.TherapyIntake, error) {
	var item domain.TherapyIntake
	var handledBy, handledAt sql.NullString
	var createdAt string
	if err := row.Scan(&item.ID, &item.TherapyID, &item.ScheduledDate, &item.ScheduledTime,
		&item.Status, &handledBy, &handledAt, &createdAt); err != nil { return nil, err }
	item.HandledByUserID = handledBy.String
	if handledAt.Valid {
		value, err := time.Parse(time.RFC3339, handledAt.String)
		if err == nil { item.HandledAt = &value }
	}
	item.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	return &item, nil
}

func (r *MedicineTherapyRepository) GetIntake(ctx context.Context, id string) (*domain.TherapyIntake, error) {
	item, err := scanMedicineIntake(r.db.QueryRowContext(ctx, intakeSelect+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) { return nil, domain.ErrIntakeNotFound }
	return item, err
}

func (r *MedicineTherapyRepository) ListIntakes(ctx context.Context, therapyID string) ([]*domain.TherapyIntake, error) {
	rows, err := r.db.QueryContext(ctx, intakeSelect+" WHERE therapy_id = ? ORDER BY scheduled_date DESC, scheduled_time DESC LIMIT 100", therapyID)
	if err != nil { return nil, err }
	defer rows.Close()
	result := make([]*domain.TherapyIntake, 0)
	for rows.Next() {
		item, scanErr := scanMedicineIntake(rows)
		if scanErr != nil { return nil, scanErr }
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *MedicineTherapyRepository) ResolveIntake(ctx context.Context, id, status, userID string) (*domain.TherapyIntake, error) {
	if status != domain.IntakeTaken && status != domain.IntakeNotTaken { return nil, domain.ErrInvalidTherapy }
	now := time.Now().UTC()
	result, err := r.db.ExecContext(ctx, `
		UPDATE medicine_therapy_intakes
		SET status = ?, handled_by_user_id = ?, handled_at = ?
		WHERE id = ? AND status = 'pending'
	`, status, userID, now.Format(time.RFC3339), id)
	if err != nil { return nil, fmt.Errorf("sqlite: resolve medicine intake: %w", err) }
	affected, err := result.RowsAffected()
	if err != nil { return nil, err }
	item, readErr := r.GetIntake(ctx, id)
	if readErr != nil { return nil, readErr }
	if affected == 0 { return item, domain.ErrIntakeAlreadyResolved }
	return item, nil
}

 // ResolveIntakeWithInventory atomically acknowledges a scheduled dose and,
 // only for the "taken" outcome, deducts the structured dose from its medicine.
 func (r *MedicineTherapyRepository) ResolveIntakeWithInventory(
  ctx context.Context,
  therapyID, intakeID, status, userID string,
  amount float64,
  unit domain.Unit,
 ) (*domain.IntakeInventoryResult, error) {
  if status != domain.IntakeTaken && status != domain.IntakeNotTaken {
   return nil, domain.ErrInvalidTherapy
  }
  if status == domain.IntakeTaken && (amount <= 0 || unit == "") {
   return nil, domain.ErrInvalidTherapy
  }

  tx, err := r.db.BeginTx(ctx, nil)
  if err != nil {
   return nil, fmt.Errorf("sqlite: begin medication intake transaction: %w", err)
  }
  defer func() { _ = tx.Rollback() }()

  var storedTherapyID, medicineID, intakeStatus, inventoryUnit string
  var remaining float64
  err = tx.QueryRowContext(ctx, `
   SELECT i.therapy_id, t.medicine_id, i.status, m.quantity, m.unit
   FROM medicine_therapy_intakes i
   JOIN medicine_therapies t ON t.id = i.therapy_id
   JOIN medicines m ON m.id = t.medicine_id
   WHERE i.id = ?
  `, intakeID).Scan(&storedTherapyID, &medicineID, &intakeStatus, &remaining, &inventoryUnit)
  if errors.Is(err, sql.ErrNoRows) {
   return nil, domain.ErrIntakeNotFound
  }
  if err != nil {
   return nil, fmt.Errorf("sqlite: load medicine intake inventory: %w", err)
  }
  if storedTherapyID != therapyID {
   return nil, domain.ErrIntakeNotFound
  }
  if intakeStatus != domain.IntakePending {
   return nil, domain.ErrIntakeAlreadyResolved
  }

  storedUnit := domain.Unit(inventoryUnit)
  if status == domain.IntakeTaken {
   if unit != storedUnit {
    return nil, domain.ErrDoseUnitMismatch
   }
   result, updateErr := tx.ExecContext(ctx, `
    UPDATE medicines
    SET quantity = quantity - ?, updated_at = ?
    WHERE id = ? AND unit = ? AND quantity >= ?
   `, amount, time.Now().UTC().Format(time.RFC3339), medicineID, string(unit), amount)
   if updateErr != nil {
    return nil, fmt.Errorf("sqlite: deduct scheduled medicine dose: %w", updateErr)
   }
   affected, affectedErr := result.RowsAffected()
   if affectedErr != nil {
    return nil, affectedErr
   }
   if affected == 0 {
    return nil, domain.ErrInsufficientInventory
   }
   remaining -= amount
  }

  now := time.Now().UTC()
  result, err := tx.ExecContext(ctx, `
   UPDATE medicine_therapy_intakes
   SET status = ?, handled_by_user_id = ?, handled_at = ?
   WHERE id = ? AND therapy_id = ? AND status = 'pending'
  `, status, userID, now.Format(time.RFC3339), intakeID, therapyID)
  if err != nil {
   return nil, fmt.Errorf("sqlite: resolve medicine intake: %w", err)
  }
  affected, err := result.RowsAffected()
  if err != nil {
   return nil, err
  }
  if affected != 1 {
   return nil, domain.ErrIntakeAlreadyResolved
  }
  intake, err := scanMedicineIntake(tx.QueryRowContext(ctx, intakeSelect+" WHERE id = ?", intakeID))
  if err != nil {
   return nil, fmt.Errorf("sqlite: read resolved medicine intake: %w", err)
  }
  if err := tx.Commit(); err != nil {
   return nil, fmt.Errorf("sqlite: commit medication intake transaction: %w", err)
  }
  return &domain.IntakeInventoryResult{
   Intake: intake,
   Medicine: &domain.Medicine{ID: medicineID, Quantity: remaining, Unit: storedUnit},
  }, nil
 }
