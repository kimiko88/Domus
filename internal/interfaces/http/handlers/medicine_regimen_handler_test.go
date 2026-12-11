package handlers_test

import (
 "context"
 "bytes"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "testing"
 "time"

 appmedicine "github.com/domus-hub/domus/internal/application/medicine"
 domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
 domainuser "github.com/domus-hub/domus/internal/domain/user"
 "github.com/domus-hub/domus/internal/infrastructure/config"
 "github.com/domus-hub/domus/internal/infrastructure/sqlite"
 "github.com/domus-hub/domus/internal/interfaces/http/handlers"
 domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
 "github.com/go-chi/chi/v5"
 "github.com/stretchr/testify/require"
)

func TestMedicineIntakeHTTPEnforcesRecipientAndHouseholdVisibility(t *testing.T) {
 ctx := context.Background()
 db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
 require.NoError(t, err)
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))

 users := sqlite.NewUserRepository(db)
 now := time.Now().UTC()
 admin := &domainuser.User{ID: "med-admin", Username: "medadmin", PasswordHash: "test-hash", Role: domainuser.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now}
 patient := &domainuser.User{ID: "med-patient", Username: "medpatient", PasswordHash: "test-hash", Role: domainuser.RoleKid, Enabled: true, CreatedAt: now, UpdatedAt: now}
 familyMember := &domainuser.User{ID: "med-family", Username: "medfamily", PasswordHash: "test-hash", Role: domainuser.RoleViewer, Enabled: true, CreatedAt: now, UpdatedAt: now}
 outsider := &domainuser.User{ID: "med-outsider", Username: "medoutsider", PasswordHash: "test-hash", Role: domainuser.RoleViewer, Enabled: true, CreatedAt: now, UpdatedAt: now}
 operator := &domainuser.User{ID: "med-operator", Username: "medoperator", PasswordHash: "test-hash", Role: domainuser.RoleOperator, Enabled: true, CreatedAt: now, UpdatedAt: now}
 guest := &domainuser.User{ID: "med-guest", Username: "medguest", PasswordHash: "test-hash", Role: domainuser.RoleGuest, Enabled: true, IsGuest: true, CreatedAt: now, UpdatedAt: now}
 for _, member := range []*domainuser.User{admin, operator, patient, familyMember, outsider, guest} {
  require.NoError(t, users.Create(ctx, member))
 }

 medicines := sqlite.NewMedicineRepository(db)
 med := &domainmedicine.Medicine{ID: "http-med", Name: "HTTP test tablets", ExpirationDate: "2028-12-31", Quantity: 20, Unit: domainmedicine.UnitTablets}
 require.NoError(t, med.Validate())
 require.NoError(t, medicines.Create(ctx, med))

 repo := sqlite.NewMedicineRegimenRepository(db)
 household := &domainmedicine.Regimen{
  ID: "http-household-regimen", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: admin.ID,
  StartsOn: "2026-01-01", DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"08:00"}},
  DeliveryScope: domainmedicine.DeliveryScopeHousehold, Timezone: "Europe/Rome", Active: true,
 }
 private := &domainmedicine.Regimen{
  ID: "http-private-regimen", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: admin.ID,
  StartsOn: "2026-01-01", DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"09:00"}},
  DeliveryScope: domainmedicine.DeliveryScopePatient, Timezone: "Europe/Rome", Active: true,
 }
 require.NoError(t, repo.CreateRegimen(ctx, household))
 require.NoError(t, repo.CreateRegimen(ctx, private))

 householdIntake, err := repo.CreateOrGetIntake(ctx, &domainmedicine.Intake{
  RegimenID: household.ID, DueAt: time.Date(2026, 1, 5, 7, 0, 0, 0, time.UTC),
 })
 require.NoError(t, err)
 privateIntake, err := repo.CreateOrGetIntake(ctx, &domainmedicine.Intake{
  RegimenID: private.ID, DueAt: time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC),
 })
 require.NoError(t, err)

 regimenService := appmedicine.NewRegimenService(repo, medicines, users)
 regimenHandler := handlers.NewMedicineRegimenHandler(regimenService)
 router := chi.NewRouter()
 regimenHandler.RegisterRoutes(router)

 request := func(actor *domainuser.User, method, path string, body any) *httptest.ResponseRecorder {
  var reqBody *bytes.Reader
  if body == nil {
   reqBody = bytes.NewReader(nil)
  } else {
   encoded, marshalErr := json.Marshal(body)
   require.NoError(t, marshalErr)
   reqBody = bytes.NewReader(encoded)
  }
  req := httptest.NewRequest(method, path, reqBody)
  req = req.WithContext(domusmw.WithUser(req.Context(), actor))
  recorder := httptest.NewRecorder()
  router.ServeHTTP(recorder, req)
  return recorder
 }

 // A patient and a household member may open a household-scoped reminder.
 regimenPayload := map[string]any{
  "medicine_id": med.ID,
  "patient_user_id": patient.ID,
  "starts_on": "2026-12-11",
  "dose_amount": 1,
  "dose_unit": string(domainmedicine.UnitTablets),
  "schedule": map[string]any{"times": []string{"08:00"}},
  "delivery_scope": string(domainmedicine.DeliveryScopePatient),
  "timezone": "Europe/Rome",
 }
 // Non-operators cannot create or change a medication plan, even when the
 // handler is invoked without the outer router middleware (defense in depth).
 require.Equal(t, http.StatusForbidden, request(familyMember, http.MethodPost, "/medicines/regimens", regimenPayload).Code)
 require.Equal(t, http.StatusForbidden, request(patient, http.MethodPost, "/medicines/regimens", regimenPayload).Code)
 require.Equal(t, http.StatusForbidden, request(guest, http.MethodPost, "/medicines/regimens", regimenPayload).Code)
 require.Equal(t, http.StatusCreated, request(operator, http.MethodPost, "/medicines/regimens", regimenPayload).Code)

 require.Equal(t, http.StatusOK, request(patient, http.MethodGet, "/medicines/intakes/"+householdIntake.ID, nil).Code)
 require.Equal(t, http.StatusOK, request(familyMember, http.MethodGet, "/medicines/intakes/"+householdIntake.ID, nil).Code)

 // Every non-guest account in this single-household installation may open
 // a household-scoped reminder; guest accounts remain excluded.
 require.Equal(t, http.StatusOK, request(outsider, http.MethodGet, "/medicines/intakes/"+householdIntake.ID, nil).Code)
 require.Equal(t, http.StatusForbidden, request(guest, http.MethodGet, "/medicines/intakes/"+householdIntake.ID, nil).Code)

 // Even a household member who received the alert cannot confirm another person's dose.
 require.Equal(t, http.StatusForbidden, request(familyMember, http.MethodPost, "/medicines/intakes/"+householdIntake.ID+"/confirm", map[string]any{"status": "taken"}).Code)
 require.Equal(t, http.StatusForbidden, request(outsider, http.MethodPost, "/medicines/intakes/"+householdIntake.ID+"/confirm", map[string]any{"status": "taken"}).Code)

 // A patient-only reminder remains private to the assigned account.
 require.Equal(t, http.StatusForbidden, request(familyMember, http.MethodGet, "/medicines/intakes/"+privateIntake.ID, nil).Code)
 require.Equal(t, http.StatusForbidden, request(outsider, http.MethodGet, "/medicines/intakes/"+privateIntake.ID, nil).Code)
 require.Equal(t, http.StatusOK, request(patient, http.MethodGet, "/medicines/intakes/"+privateIntake.ID, nil).Code)

 // Only the assigned person may confirm; repeated requests cannot decrement twice.
 confirmed := request(patient, http.MethodPost, "/medicines/intakes/"+householdIntake.ID+"/confirm", map[string]any{"status": "taken"})
 require.Equal(t, http.StatusOK, confirmed.Code)
 require.Equal(t, http.StatusConflict, request(patient, http.MethodPost, "/medicines/intakes/"+householdIntake.ID+"/confirm", map[string]any{"status": "taken"}).Code)
 updatedMedicine, err := medicines.GetByID(ctx, med.ID)
 require.NoError(t, err)
 require.Equal(t, 19.0, updatedMedicine.Quantity)

 // List endpoints enforce the same delivery scope as single-item links.
 var familyRegimens []*domainmedicine.Regimen
 familyRegimenResponse := request(familyMember, http.MethodGet, "/medicines/regimens", nil)
 require.Equal(t, http.StatusOK, familyRegimenResponse.Code)
 require.NoError(t, json.Unmarshal(familyRegimenResponse.Body.Bytes(), &familyRegimens))
 require.NotEmpty(t, familyRegimens)
 for _, item := range familyRegimens {
  require.NotEqual(t, private.ID, item.ID, "family members must not see patient-only regimens they did not create")
 }
 var patientRegimens []*domainmedicine.Regimen
 patientRegimenResponse := request(patient, http.MethodGet, "/medicines/regimens", nil)
 require.Equal(t, http.StatusOK, patientRegimenResponse.Code)
 require.NoError(t, json.Unmarshal(patientRegimenResponse.Body.Bytes(), &patientRegimens))
 require.GreaterOrEqual(t, len(patientRegimens), 3, "the assigned patient can see all of their regimens")
 require.Equal(t, http.StatusForbidden, request(guest, http.MethodGet, "/medicines/regimens", nil).Code)

 var familyIntakes []*domainmedicine.Intake
 familyIntakeResponse := request(familyMember, http.MethodGet, "/medicines/intakes", nil)
 require.Equal(t, http.StatusOK, familyIntakeResponse.Code)
 require.NoError(t, json.Unmarshal(familyIntakeResponse.Body.Bytes(), &familyIntakes))
 require.Len(t, familyIntakes, 1, "the family list contains only household-shared intake events")
 require.Equal(t, householdIntake.ID, familyIntakes[0].ID)
 var patientIntakes []*domainmedicine.Intake
 patientIntakeResponse := request(patient, http.MethodGet, "/medicines/intakes", nil)
 require.Equal(t, http.StatusOK, patientIntakeResponse.Code)
 require.NoError(t, json.Unmarshal(patientIntakeResponse.Body.Bytes(), &patientIntakes))
 require.Len(t, patientIntakes, 2, "the assigned patient can see private and household intake events")
 require.Equal(t, http.StatusForbidden, request(guest, http.MethodGet, "/medicines/intakes", nil).Code)
}
