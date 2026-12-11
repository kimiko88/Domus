package notification_test
import (
 "context"
 "log/slog"
 "path/filepath"
 "database/sql"
 "testing"
 "time"
 domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
 "github.com/domus-hub/domus/internal/domain/user"
 appnotification "github.com/domus-hub/domus/internal/application/notification"
 "github.com/domus-hub/domus/internal/infrastructure/config"
 "github.com/domus-hub/domus/internal/infrastructure/sqlite"
 "github.com/stretchr/testify/require"
)
func TestMedicineRegimenSchedulerMaterializesDueOccurrencesAcrossRestart(t *testing.T) {
 ctx := context.Background()
 db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
 require.NoError(t, err)
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))
 now := time.Date(2026, 1, 4, 12, 0, 0, 0, time.UTC)
 users := sqlite.NewUserRepository(db)
 patient := &user.User{ID: "scheduler-patient", Username: "scheduler-patient", PasswordHash: "test-hash", Role: user.RoleKid, Enabled: true, CreatedAt: now, UpdatedAt: now}
 require.NoError(t, users.Create(ctx, patient))
 medicines := sqlite.NewMedicineRepository(db)
 med := &domainmedicine.Medicine{ID: "scheduler-medicine", Name: "Scheduler tablets", ExpirationDate: "2028-12-31", Quantity: 30, Unit: domainmedicine.UnitTablets}
 require.NoError(t, med.Validate())
 require.NoError(t, medicines.Create(ctx, med))
 regimens := sqlite.NewMedicineRegimenRepository(db)
 end := "2026-01-10"
 regimen := &domainmedicine.Regimen{
  ID: "scheduler-regimen", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: patient.ID,
  StartsOn: "2026-01-05", EndsOn: &end, DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"07:30", "08:00", "13:00"}, Weekdays: []int{1}},
  DeliveryScope: domainmedicine.DeliveryScopeHousehold, Timezone: "Europe/Rome", Active: true,
 }
 require.NoError(t, regimens.CreateRegimen(ctx, regimen))
 location, err := time.LoadLocation("Europe/Rome")
 require.NoError(t, err)
 scheduler := appnotification.NewMedicineRegimenScheduler(regimens, users, nil, time.Minute, slog.Default())
 mondayMorning := time.Date(2026, 1, 5, 8, 2, 0, 0, location)
 require.NoError(t, scheduler.Check(ctx, mondayMorning))
 intakes, err := regimens.ListIntakes(ctx, 50)
 require.NoError(t, err)
 require.Len(t, intakes, 2)
 seenTimes := map[string]bool{}
 for _, intake := range intakes {
  seenTimes[intake.DueAt.In(location).Format("15:04")] = true
  require.Equal(t, domainmedicine.DeliveryScopeHousehold, intake.DeliveryScope)
 }
 require.True(t, seenTimes["07:30"])
 require.True(t, seenTimes["08:00"])
 require.False(t, seenTimes["13:00"])
 require.NoError(t, scheduler.Check(ctx, mondayMorning))
 intakes, err = regimens.ListIntakes(ctx, 50)
 require.NoError(t, err)
 require.Len(t, intakes, 2)
 mondayAfternoon := time.Date(2026, 1, 5, 13, 2, 0, 0, location)
 require.NoError(t, scheduler.Check(ctx, mondayAfternoon))
 intakes, err = regimens.ListIntakes(ctx, 50)
 require.NoError(t, err)
 require.Len(t, intakes, 3)
 tuesday := time.Date(2026, 1, 6, 13, 2, 0, 0, location)
 require.NoError(t, scheduler.Check(ctx, tuesday))
 intakes, err = regimens.ListIntakes(ctx, 50)
 require.NoError(t, err)
 require.Len(t, intakes, 3)
}
func TestMedicineRegimenSchedulerSkipsNonexistentDSTWallTime(t *testing.T) {
 ctx := context.Background()
 db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
 require.NoError(t, err)
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))
 now := time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)
 users := sqlite.NewUserRepository(db)
 patient := &user.User{ID: "dst-patient", Username: "dst-patient", PasswordHash: "test-hash", Role: user.RoleKid, Enabled: true, CreatedAt: now, UpdatedAt: now}
 require.NoError(t, users.Create(ctx, patient))
 medicines := sqlite.NewMedicineRepository(db)
 med := &domainmedicine.Medicine{ID: "dst-medicine", Name: "DST test", ExpirationDate: "2028-12-31", Quantity: 10, Unit: domainmedicine.UnitTablets}
 require.NoError(t, med.Validate())
 require.NoError(t, medicines.Create(ctx, med))
 regimens := sqlite.NewMedicineRegimenRepository(db)
 regimen := &domainmedicine.Regimen{
  ID: "dst-regimen", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: patient.ID,
  StartsOn: "2026-03-29", DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"02:30"}},
  DeliveryScope: domainmedicine.DeliveryScopePatient, Timezone: "Europe/Rome", Active: true,
 }
 require.NoError(t, regimens.CreateRegimen(ctx, regimen))
 location, err := time.LoadLocation("Europe/Rome")
 require.NoError(t, err)
 scheduler := appnotification.NewMedicineRegimenScheduler(regimens, users, nil, time.Minute, slog.Default())
 afterJump := time.Date(2026, 3, 29, 3, 5, 0, 0, location)
 require.NoError(t, scheduler.Check(ctx, afterJump))
 intakes, err := regimens.ListIntakes(ctx, 10)
 require.NoError(t, err)
 require.Empty(t, intakes, "02:30 does not exist when the clock jumps forward")
}

func TestMedicineRegimenSchedulerFailsClosedForInvalidTimezone(t *testing.T) {
 ctx := context.Background()
 db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
 require.NoError(t, err)
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))

 now := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
 users := sqlite.NewUserRepository(db)
 patient := &user.User{ID: "bad-zone-patient", Username: "bad-zone-patient", PasswordHash: "test-hash", Role: user.RoleKid, Enabled: true, CreatedAt: now, UpdatedAt: now}
 require.NoError(t, users.Create(ctx, patient))
 medicines := sqlite.NewMedicineRepository(db)
 med := &domainmedicine.Medicine{ID: "bad-zone-medicine", Name: "Timezone test", ExpirationDate: "2028-12-31", Quantity: 10, Unit: domainmedicine.UnitTablets}
 require.NoError(t, med.Validate())
 require.NoError(t, medicines.Create(ctx, med))

 regimens := sqlite.NewMedicineRegimenRepository(db)
 regimen := &domainmedicine.Regimen{
  ID: "bad-zone-regimen", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: patient.ID,
  StartsOn: "2026-01-05", DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"08:00"}},
  DeliveryScope: domainmedicine.DeliveryScopePatient, Timezone: "Not/A_Real_Zone", Active: true,
 }
 require.NoError(t, regimens.CreateRegimen(ctx, regimen))

 scheduler := appnotification.NewMedicineRegimenScheduler(regimens, users, nil, time.Minute, slog.Default())
 err = scheduler.Check(ctx, now)
 require.Error(t, err, "invalid saved timezones must not silently fall back to UTC")
 intakes, err := regimens.ListIntakes(ctx, 10)
 require.NoError(t, err)
 require.Empty(t, intakes)
}

func TestMedicineRegimenSchedulerKeepsOccurrenceIdempotentAfterDatabaseRestart(t *testing.T) {
 ctx := context.Background()
 databasePath := filepath.Join(t.TempDir(), "domus-medicine-restart.db")
 openDatabase := func() *sql.DB {
  db, err := sqlite.Open(config.DatabaseConfig{Path: databasePath, WALMode: false})
  require.NoError(t, err)
  return db
 }

 db := openDatabase()
 require.NoError(t, sqlite.Migrate(ctx, db))
 now := time.Date(2026, 12, 11, 6, 59, 0, 0, time.UTC) // 07:59 in Europe/Rome.
 users := sqlite.NewUserRepository(db)
 patient := &user.User{ID: "restart-patient", Username: "restart-patient", PasswordHash: "test-hash", Role: user.RoleKid, Enabled: true, CreatedAt: now, UpdatedAt: now}
 require.NoError(t, users.Create(ctx, patient))
 medicines := sqlite.NewMedicineRepository(db)
 med := &domainmedicine.Medicine{ID: "restart-medicine", Name: "Restart tablets", ExpirationDate: "2028-12-31", Quantity: 10, Unit: domainmedicine.UnitTablets}
 require.NoError(t, med.Validate())
 require.NoError(t, medicines.Create(ctx, med))
 regimens := sqlite.NewMedicineRegimenRepository(db)
 regimen := &domainmedicine.Regimen{
  ID: "restart-regimen", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: patient.ID,
  StartsOn: "2026-12-11", DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"07:30", "08:00"}},
  DeliveryScope: domainmedicine.DeliveryScopeHousehold, Timezone: "Europe/Rome", Active: true,
 }
 require.NoError(t, regimens.CreateRegimen(ctx, regimen))
 location, err := time.LoadLocation("Europe/Rome")
 require.NoError(t, err)
 scheduler := appnotification.NewMedicineRegimenScheduler(regimens, users, nil, time.Minute, slog.Default())
 beforeRestart := time.Date(2026, 12, 11, 8, 2, 0, 0, location)
 require.NoError(t, scheduler.Check(ctx, beforeRestart))
 first, err := regimens.ListIntakes(ctx, 10)
 require.NoError(t, err)
 require.Len(t, first, 2)
 require.NoError(t, db.Close())

 // Reopen the same SQLite file with entirely new repositories and scheduler.
 db = openDatabase()
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))
 reopenedUsers := sqlite.NewUserRepository(db)
 reopenedRegimens := sqlite.NewMedicineRegimenRepository(db)
 restarted := appnotification.NewMedicineRegimenScheduler(reopenedRegimens, reopenedUsers, nil, time.Minute, slog.Default())
 require.NoError(t, restarted.Check(ctx, beforeRestart))
 second, err := reopenedRegimens.ListIntakes(ctx, 10)
 require.NoError(t, err)
 require.Len(t, second, 2, "the persisted occurrence unique key prevents duplicates after restart")
 for i := range first {
  require.Equal(t, first[i].ID, second[i].ID)
  require.Equal(t, first[i].DueAt, second[i].DueAt)
 }
}
