package medicine

import (
 "context"
 "errors"
 "time"
)

var (
 ErrInvalidRegimen=errors.New("medicine: invalid regimen")
 ErrRegimenForbidden=errors.New("medicine: only administrators and operators can create medicine regimens")
 ErrRegimenNotFound=errors.New("medicine: regimen not found")
 ErrIntakeNotFound=errors.New("medicine: intake not found")
 ErrIntakeAlreadyResolved=errors.New("medicine: intake has already been resolved")
 ErrIntakeForbidden=errors.New("medicine: only the assigned person can confirm this intake")
)
type DeliveryScope string
const(DeliveryScopePatient DeliveryScope="patient";DeliveryScopeHousehold DeliveryScope="household")
type IntakeStatus string
const(IntakePending IntakeStatus="pending";IntakeTaken IntakeStatus="taken";IntakeNotTaken IntakeStatus="not_taken")
type RegimenSchedule struct{Times []string `json:"times"`;Weekdays []int `json:"weekdays,omitempty"`}
type Regimen struct{
 ID string `json:"id"`;MedicineID string `json:"medicine_id"`;MedicineName string `json:"medicine_name,omitempty"`
 PatientUserID string `json:"patient_user_id"`;PatientUsername string `json:"patient_username,omitempty"`;CreatedByUserID string `json:"created_by_user_id"`
 StartsOn string `json:"starts_on"`;EndsOn *string `json:"ends_on,omitempty"`;DoseAmount float64 `json:"dose_amount"`;DoseUnit Unit `json:"dose_unit"`
 Schedule RegimenSchedule `json:"schedule"`;Notes string `json:"notes,omitempty"`;DeliveryScope DeliveryScope `json:"delivery_scope"`
 Timezone string `json:"timezone"`;Active bool `json:"active"`;CreatedAt time.Time `json:"created_at"`;UpdatedAt time.Time `json:"updated_at"`
}
type Intake struct{
 ID string `json:"id"`;RegimenID string `json:"regimen_id"`;MedicineID string `json:"medicine_id"`;MedicineName string `json:"medicine_name,omitempty"`
 PatientUserID string `json:"patient_user_id"`;PatientUsername string `json:"patient_username,omitempty"`;DueAt time.Time `json:"due_at"`
 DeliveryScope DeliveryScope `json:"delivery_scope"`
 Status IntakeStatus `json:"status"`;Amount float64 `json:"amount"`;Unit Unit `json:"unit"`;ConfirmedByUserID string `json:"confirmed_by_user_id,omitempty"`
 ConfirmedByUsername string `json:"confirmed_by_username,omitempty"`;ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`;Notes string `json:"notes,omitempty"`;CreatedAt time.Time `json:"created_at"`
}
type RegimenRepository interface{
 CreateRegimen(context.Context,*Regimen)error
 ListRegimens(context.Context)([]*Regimen,error)
 GetRegimen(context.Context,string)(*Regimen,error)
 SetRegimenActive(context.Context,string,bool)error
 DeleteRegimen(context.Context,string)error
 CreateOrGetIntake(context.Context,*Intake)(*Intake,error)
 ListIntakes(context.Context,int)([]*Intake,error)
 GetIntake(context.Context,string)(*Intake,error)
 ConfirmIntake(context.Context,string,string,IntakeStatus,string)(*Intake,error)
}
