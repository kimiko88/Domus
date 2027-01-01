// Package medicine contains household medication plans and their dose history.
package medicine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidTherapy = errors.New("medicine: invalid therapy")
	ErrTherapyNotFound = errors.New("medicine: therapy not found")
	ErrIntakeNotFound = errors.New("medicine: intake not found")
	ErrIntakeAlreadyResolved = errors.New("medicine: intake already resolved")
	ErrInsufficientInventory = errors.New("medicine: insufficient inventory for scheduled dose")
	ErrDoseUnitMismatch = errors.New("medicine: scheduled dose unit does not match package inventory unit")
)

const (
	IntakePending  = "pending"
	IntakeTaken    = "taken"
	IntakeNotTaken = "not_taken"
)

// Therapy is a scheduled medication course. Inventory remains on Medicine;
// a Therapy describes who takes it, when, and for which date range.
type Therapy struct {
	ID             string    `json:"id"`
	MedicineID     string    `json:"medicine_id"`
	MedicineName   string    `json:"medicine_name,omitempty"`
	AssignedUserID string    `json:"assigned_user_id"`
	AssignedName   string    `json:"assigned_name,omitempty"`
	Dose           string    `json:"dose"`
	DoseQuantity   float64   `json:"dose_quantity,omitempty"`
	DoseUnit       Unit      `json:"dose_unit,omitempty"`
	Instructions   string    `json:"instructions,omitempty"`
	Times          []string  `json:"times"`
	StartDate      string    `json:"start_date"`
	EndDate        string    `json:"end_date"`
	NotifyFamily   bool      `json:"notify_family"`
	Active         bool      `json:"active"`
	CreatedBy      string    `json:"created_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TherapyIntake is one occurrence of a planned dose and its confirmation.
type TherapyIntake struct {
	ID                string     `json:"id"`
	TherapyID         string     `json:"therapy_id"`
	ScheduledDate     string     `json:"scheduled_date"`
	ScheduledTime     string     `json:"scheduled_time"`
	Status            string     `json:"status"`
	HandledByUserID   string     `json:"handled_by_user_id,omitempty"`
	HandledAt         *time.Time `json:"handled_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// Validate normalizes and checks the user-editable therapy fields.
func (t *Therapy) Validate() error {
	t.MedicineID = strings.TrimSpace(t.MedicineID)
	t.AssignedUserID = strings.TrimSpace(t.AssignedUserID)
	t.Dose = strings.TrimSpace(t.Dose)
	t.Instructions = strings.TrimSpace(t.Instructions)
	t.StartDate = strings.TrimSpace(t.StartDate)
	t.EndDate = strings.TrimSpace(t.EndDate)
	if t.MedicineID == "" || t.AssignedUserID == "" || t.Dose == "" || len(t.Dose) > 120 || len(t.Instructions) > 500 || t.DoseQuantity < 0 || math.IsNaN(t.DoseQuantity) || math.IsInf(t.DoseQuantity, 0) {
		return ErrInvalidTherapy
	}
	if t.DoseQuantity > 0 {
		switch t.DoseUnit {
		case UnitTablets, UnitSachets, UnitDrops, UnitMl, UnitPieces, UnitPack:
		default:
			return fmt.Errorf("%w: a structured dose requires a supported inventory unit", ErrInvalidTherapy)
		}
	} else if t.DoseUnit != "" {
		return fmt.Errorf("%w: dose_unit requires a positive dose_quantity", ErrInvalidTherapy)
	}
	start, startErr := time.Parse("2006-01-02", t.StartDate)
	end, endErr := time.Parse("2006-01-02", t.EndDate)
	if startErr != nil || endErr != nil || end.Before(start) {
		return fmt.Errorf("%w: start_date and end_date must be valid and end_date cannot precede start_date", ErrInvalidTherapy)
	}
	if len(t.Times) == 0 || len(t.Times) > 8 {
		return fmt.Errorf("%w: between one and eight daily times are required", ErrInvalidTherapy)
	}
	seen := make(map[string]struct{}, len(t.Times))
	for i, value := range t.Times {
		value = strings.TrimSpace(value)
		parsed, err := time.Parse("15:04", value)
		if err != nil || parsed.Format("15:04") != value {
			return fmt.Errorf("%w: times must use HH:MM", ErrInvalidTherapy)
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("%w: duplicate scheduled time", ErrInvalidTherapy)
		}
		seen[value] = struct{}{}
		t.Times[i] = value
	}
	sort.Strings(t.Times)
	return nil
}

// TherapyRepository persists treatment plans and individual intake acknowledgements.
// IntakeInventoryResult is the committed outcome of a therapy confirmation.
type IntakeInventoryResult struct {
	Intake   *TherapyIntake `json:"intake"`
	Medicine *Medicine      `json:"medicine"`
}

// AtomicTherapyInventoryRepository resolves the scheduled intake and adjusts
// medicine stock inside one database transaction. Implementations must reject
// duplicate confirmations and insufficient inventory without partial writes.
type AtomicTherapyInventoryRepository interface {
	ResolveIntakeWithInventory(ctx context.Context, therapyID, intakeID, status, userID string, amount float64, unit Unit) (*IntakeInventoryResult, error)
}

type TherapyRepository interface {
	ListTherapies(ctx context.Context, medicineID string) ([]*Therapy, error)
	GetTherapy(ctx context.Context, id string) (*Therapy, error)
	SaveTherapy(ctx context.Context, therapy *Therapy) error
	DeleteTherapy(ctx context.Context, id string) error
	ListActiveTherapies(ctx context.Context, date string) ([]*Therapy, error)
	CreateIntakeIfAbsent(ctx context.Context, therapyID, date, scheduledTime string) (*TherapyIntake, bool, error)
	GetIntake(ctx context.Context, id string) (*TherapyIntake, error)
	ListIntakes(ctx context.Context, therapyID string) ([]*TherapyIntake, error)
	ResolveIntake(ctx context.Context, id, status, userID string) (*TherapyIntake, error)
}
