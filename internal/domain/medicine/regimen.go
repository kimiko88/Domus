package medicine

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInvalidRegimen = errors.New("medicine: invalid regimen")
	ErrRegimenNotFound = errors.New("medicine: regimen not found")
	ErrIntakeNotFound = errors.New("medicine: intake not found")
	ErrIntakeAlreadyResolved = errors.New("medicine: intake has already been resolved")
	ErrIntakeForbidden = errors.New("medicine: only the assigned person can confirm this intake")
)

type DeliveryScope string

const (
	DeliveryScopePatient DeliveryScope = "patient"
	DeliveryScopeHousehold DeliveryScope = "household"
)

type IntakeStatus string

const (
	IntakePending IntakeStatus = "pending"
	IntakeTaken IntakeStatus = "taken"
	IntakeNotTaken IntakeStatus = "not_taken"
)

// RegimenSchedule defines daily times and optional ISO weekdays (Monday=1..Sunday=7).
// An empty weekday list means every day.
type RegimenSchedule struct {
	Times []string `json:"times"`
	Weekdays []int `json:"weekdays,omitempty"`
}

// Regimen describes a user-specific course of treatment. It stores the prescribed
// schedule as entered by the household; Domus does not infer or recommend doses.
type Regimen struct {
	ID string `json:"id"`
	MedicineID string `json:"medicine_id"`
	MedicineName string `json:"medicine_name,omitempty"`
	PatientUserID string `json:"patient_user_id"`
	PatientUsername string `json:"patient_username,omitempty"`
	CreatedByUserID string `json:"created_by_user_id"`
	StartsOn string `json:"starts_on"`
	EndsOn *string `json:"ends_on,omitempty"`
	DoseAmount float64 `json:"dose_amount"`
	DoseUnit Unit `json:"dose_unit"`
	Schedule RegimenSchedule `json:"schedule"`
	Notes string `json:"notes,omitempty"`
	DeliveryScope DeliveryScope `json:"delivery_scope"`
	Timezone string `json:"timezone"`
	Active bool `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Intake is an immutable scheduled occurrence with a mutable confirmation state.
type Intake struct {
	ID string `json:"id"`
	RegimenID string `json:"regimen_id"`
	MedicineID string `json:"medicine_id"`
	MedicineName string `json:"medicine_name,omitempty"`
	PatientUserID string `json:"patient_user_id"`
	PatientUsername string `json:"patient_username,omitempty"`
	DueAt time.Time `json:"due_at"`
	Status IntakeStatus `json:"status"`
	Amount float64 `json:"amount"`
	Unit Unit `json:"unit"`
	ConfirmedByUserID string `json:"confirmed_by_user_id,omitempty"`
	ConfirmedByUsername string `json:"confirmed_by_username,omitempty"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	Notes string `json:"notes,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type RegimenRepository interface {
	CreateRegimen(ctx context.Context, item *Regimen) error
	ListRegimens(ctx context.Context) ([]*Regimen, error)
	GetRegimen(ctx context.Context, id string) (*Regimen, error)
	SetRegimenActive(ctx context.Context, id string, active bool) error
	DeleteRegimen(ctx context.Context, id string) error
	CreateOrGetIntake(ctx context.Context, item *Intake) (*Intake, error)
	ListIntakes(ctx context.Context, limit int) ([]*Intake, error)
	GetIntake(ctx context.Context, id string) (*Intake, error)
	ConfirmIntake(ctx context.Context, id, actorUserID string, status IntakeStatus, notes string) (*Intake, error)
}
