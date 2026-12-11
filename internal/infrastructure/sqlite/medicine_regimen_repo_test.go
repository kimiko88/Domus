package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"sync"
	"sync/atomic"

	domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/require"
)

func TestMedicineRegimenIntakeConfirmationIsAtomicAndIdempotent(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))

	users := sqlite.NewUserRepository(db)
	now := time.Now().UTC()
	patient := &user.User{
		ID: "patient-regimen-test", Username: "patient", PasswordHash: "test-hash",
		Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, users.Create(ctx, patient))

	medicines := sqlite.NewMedicineRepository(db)
	med := &domainmedicine.Medicine{
		ID: "medicine-regimen-test", Name: "Test tablets", ExpirationDate: "2028-12-31",
		Quantity: 10, Unit: domainmedicine.UnitTablets,
	}
	require.NoError(t, med.Validate())
	require.NoError(t, medicines.Create(ctx, med))

	repo := sqlite.NewMedicineRegimenRepository(db)
	regimen := &domainmedicine.Regimen{
		ID: "regimen-test", MedicineID: med.ID, PatientUserID: patient.ID,
		CreatedByUserID: patient.ID, StartsOn: now.Format("2006-01-02"),
		DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
		Schedule: domainmedicine.RegimenSchedule{Times: []string{"08:00"}},
		DeliveryScope: domainmedicine.DeliveryScopePatient, Timezone: "UTC", Active: true,
	}
	require.NoError(t, repo.CreateRegimen(ctx, regimen))

	due := now.Truncate(time.Minute)
	first, err := repo.CreateOrGetIntake(ctx, &domainmedicine.Intake{
		RegimenID: regimen.ID, DueAt: due, Status: domainmedicine.IntakePending,
	})
	require.NoError(t, err)
	second, err := repo.CreateOrGetIntake(ctx, &domainmedicine.Intake{
		RegimenID: regimen.ID, DueAt: due, Status: domainmedicine.IntakePending,
	})
	require.NoError(t, err)
	require.Equal(t, first.ID, second.ID, "one scheduled slot must create one intake only")

	_, err = repo.ConfirmIntake(ctx, first.ID, "another-family-member", domainmedicine.IntakeTaken, "")
	require.ErrorIs(t, err, domainmedicine.ErrIntakeForbidden)

	confirmed, err := repo.ConfirmIntake(ctx, first.ID, patient.ID, domainmedicine.IntakeTaken, "No side effects")
	require.NoError(t, err)
	require.Equal(t, domainmedicine.IntakeTaken, confirmed.Status)
	require.Equal(t, patient.Username, confirmed.ConfirmedByUsername)
	require.Equal(t, "No side effects", confirmed.Notes)

	updatedMedicine, err := medicines.GetByID(ctx, med.ID)
	require.NoError(t, err)
	require.Equal(t, 9.0, updatedMedicine.Quantity)

	_, err = repo.ConfirmIntake(ctx, first.ID, patient.ID, domainmedicine.IntakeTaken, "")
	require.True(t, errors.Is(err, domainmedicine.ErrIntakeAlreadyResolved),
		"a repeated notification action must not decrement stock a second time")
	updatedMedicine, err = medicines.GetByID(ctx, med.ID)
	require.NoError(t, err)
	require.Equal(t, 9.0, updatedMedicine.Quantity)
}

func TestMedicineRegimenNotTakenDoesNotDecrementStock(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))

	now := time.Now().UTC()
	users := sqlite.NewUserRepository(db)
	patient := &user.User{ID: "patient-not-taken", Username: "patient2", PasswordHash: "test-hash", Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, users.Create(ctx, patient))
	medicines := sqlite.NewMedicineRepository(db)
	med := &domainmedicine.Medicine{ID: "medicine-not-taken", Name: "Test syrup", ExpirationDate: "2028-12-31", Quantity: 50, Unit: domainmedicine.UnitMl}
	require.NoError(t, med.Validate())
	require.NoError(t, medicines.Create(ctx, med))
	repo := sqlite.NewMedicineRegimenRepository(db)
	regimen := &domainmedicine.Regimen{ID:"regimen-not-taken", MedicineID:med.ID, PatientUserID:patient.ID, CreatedByUserID:patient.ID, StartsOn:now.Format("2006-01-02"), DoseAmount:5, DoseUnit:domainmedicine.UnitMl, Schedule:domainmedicine.RegimenSchedule{Times:[]string{"09:00"}}, DeliveryScope:domainmedicine.DeliveryScopePatient, Timezone:"UTC", Active:true}
	require.NoError(t, repo.CreateRegimen(ctx, regimen))
	intake, err := repo.CreateOrGetIntake(ctx, &domainmedicine.Intake{RegimenID:regimen.ID, DueAt:now.Truncate(time.Minute), Status:domainmedicine.IntakePending})
	require.NoError(t, err)
	confirmed, err := repo.ConfirmIntake(ctx, intake.ID, patient.ID, domainmedicine.IntakeNotTaken, "Dose missed")
	require.NoError(t, err)
	require.Equal(t, domainmedicine.IntakeNotTaken, confirmed.Status)
	updated, err := medicines.GetByID(ctx, med.ID)
	require.NoError(t, err)
	require.Equal(t, 50.0, updated.Quantity)
}

func TestMedicineRegimenConcurrentConfirmationConsumesStockOnce(t *testing.T) {
 ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
 db,err:=sqlite.Open(config.DatabaseConfig{Path:":memory:",WALMode:false,MaxOpenConns:1})
 require.NoError(t,err);defer db.Close();require.NoError(t,sqlite.Migrate(ctx,db))
 now:=time.Now().UTC();users:=sqlite.NewUserRepository(db)
 patient:=&user.User{ID:"patient-race",Username:"patient-race",PasswordHash:"test-hash",Role:user.RoleAdmin,Enabled:true,CreatedAt:now,UpdatedAt:now}
 require.NoError(t,users.Create(ctx,patient))
 medicines:=sqlite.NewMedicineRepository(db)
 med:=&domainmedicine.Medicine{ID:"medicine-race",Name:"Race tablets",ExpirationDate:"2028-12-31",Quantity:20,Unit:domainmedicine.UnitTablets}
 require.NoError(t,med.Validate());require.NoError(t,medicines.Create(ctx,med))
 repo:=sqlite.NewMedicineRegimenRepository(db)
 regimen:=&domainmedicine.Regimen{ID:"regimen-race",MedicineID:med.ID,PatientUserID:patient.ID,CreatedByUserID:patient.ID,StartsOn:now.Format("2006-01-02"),DoseAmount:2,DoseUnit:domainmedicine.UnitTablets,Schedule:domainmedicine.RegimenSchedule{Times:[]string{"08:00"}},DeliveryScope:domainmedicine.DeliveryScopePatient,Timezone:"UTC",Active:true}
 require.NoError(t,repo.CreateRegimen(ctx,regimen))
 intake,err:=repo.CreateOrGetIntake(ctx,&domainmedicine.Intake{RegimenID:regimen.ID,DueAt:now.Truncate(time.Minute)})
 require.NoError(t,err)
 const workers=12
 var wg sync.WaitGroup
 var successes atomic.Int32
 errs:=make(chan error,workers)
 for i:=0;i<workers;i++{wg.Add(1);go func(){defer wg.Done();_,e:=repo.ConfirmIntake(ctx,intake.ID,patient.ID,domainmedicine.IntakeTaken,"");if e==nil{successes.Add(1)}else{errs<-e}}()}
 wg.Wait();close(errs)
 require.EqualValues(t,1,successes.Load())
 for e:=range errs{require.ErrorIs(t,e,domainmedicine.ErrIntakeAlreadyResolved)}
 updated,err:=medicines.GetByID(ctx,med.ID);require.NoError(t,err);require.Equal(t,18.0,updated.Quantity)
}
func TestMedicineIntakeHistorySurvivesMedicineDeletion(t *testing.T) {
 ctx:=context.Background();db,err:=sqlite.Open(config.DatabaseConfig{Path:":memory:",WALMode:false})
 require.NoError(t,err);defer db.Close();require.NoError(t,sqlite.Migrate(ctx,db))
 now:=time.Now().UTC();users:=sqlite.NewUserRepository(db)
 patient:=&user.User{ID:"patient-deleted",Username:"patient-deleted",PasswordHash:"test-hash",Role:user.RoleAdmin,Enabled:true,CreatedAt:now,UpdatedAt:now}
 require.NoError(t,users.Create(ctx,patient))
 medicines:=sqlite.NewMedicineRepository(db)
 med:=&domainmedicine.Medicine{ID:"medicine-deleted",Name:"Archived tablets",ExpirationDate:"2028-12-31",Quantity:3,Unit:domainmedicine.UnitTablets}
 require.NoError(t,med.Validate());require.NoError(t,medicines.Create(ctx,med))
 repo:=sqlite.NewMedicineRegimenRepository(db)
 regimen:=&domainmedicine.Regimen{ID:"regimen-deleted",MedicineID:med.ID,PatientUserID:patient.ID,CreatedByUserID:patient.ID,StartsOn:now.Format("2006-01-02"),DoseAmount:1,DoseUnit:domainmedicine.UnitTablets,Schedule:domainmedicine.RegimenSchedule{Times:[]string{"08:00"}},DeliveryScope:domainmedicine.DeliveryScopeHousehold,Timezone:"UTC",Active:true}
 require.NoError(t,repo.CreateRegimen(ctx,regimen))
 intake,err:=repo.CreateOrGetIntake(ctx,&domainmedicine.Intake{RegimenID:regimen.ID,DueAt:now.Truncate(time.Minute)})
 require.NoError(t,err)
 _,err=db.ExecContext(ctx,"DELETE FROM medicines WHERE id = ?",med.ID);require.NoError(t,err)
 confirmed,err:=repo.ConfirmIntake(ctx,intake.ID,patient.ID,domainmedicine.IntakeTaken,"Archived item")
 require.NoError(t,err);require.Equal(t,domainmedicine.IntakeTaken,confirmed.Status)
 require.Equal(t,"Archived tablets",confirmed.MedicineName)
 require.Equal(t,domainmedicine.DeliveryScopeHousehold,confirmed.DeliveryScope)
}

func TestMedicineIntakeHistorySurvivesRegimenDeletion(t *testing.T) {
 ctx := context.Background()
 db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
 require.NoError(t, err)
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))

 now := time.Now().UTC()
 users := sqlite.NewUserRepository(db)
 patient := &user.User{ID: "patient-regimen-removed", Username: "patient-regimen-removed", PasswordHash: "test-hash", Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now}
 require.NoError(t, users.Create(ctx, patient))
 medicines := sqlite.NewMedicineRepository(db)
 med := &domainmedicine.Medicine{ID: "medicine-regimen-removed", Name: "Regimen archive tablets", ExpirationDate: "2028-12-31", Quantity: 10, Unit: domainmedicine.UnitTablets}
 require.NoError(t, med.Validate())
 require.NoError(t, medicines.Create(ctx, med))

 repo := sqlite.NewMedicineRegimenRepository(db)
 regimen := &domainmedicine.Regimen{
  ID: "regimen-removed", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: patient.ID,
  StartsOn: now.Format("2006-01-02"), DoseAmount: 2, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"08:00"}},
  DeliveryScope: domainmedicine.DeliveryScopeHousehold, Timezone: "UTC", Active: true,
 }
 require.NoError(t, repo.CreateRegimen(ctx, regimen))
 intake, err := repo.CreateOrGetIntake(ctx, &domainmedicine.Intake{RegimenID: regimen.ID, DueAt: now.Truncate(time.Minute)})
 require.NoError(t, err)

 require.NoError(t, repo.DeleteRegimen(ctx, regimen.ID))
 archived, err := repo.GetIntake(ctx, intake.ID)
 require.NoError(t, err)
 require.Empty(t, archived.RegimenID)
 require.Equal(t, "Regimen archive tablets", archived.MedicineName)
 require.Equal(t, domainmedicine.DeliveryScopeHousehold, archived.DeliveryScope)

 confirmed, err := repo.ConfirmIntake(ctx, intake.ID, patient.ID, domainmedicine.IntakeTaken, "Confirmed after regimen removal")
 require.NoError(t, err)
 require.Equal(t, domainmedicine.IntakeTaken, confirmed.Status)
 require.Empty(t, confirmed.RegimenID)
 updatedMedicine, err := medicines.GetByID(ctx, med.ID)
 require.NoError(t, err)
 require.Equal(t, 8.0, updatedMedicine.Quantity)
}

func TestMedicineRegimenRepositoryRejectsCorruptPersistedTimestamps(t *testing.T) {
 ctx := context.Background()
 db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
 require.NoError(t, err)
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))

 now := time.Now().UTC()
 users := sqlite.NewUserRepository(db)
 patient := &user.User{ID: "patient-corrupt-time", Username: "patient-corrupt-time", PasswordHash: "test-hash", Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now}
 require.NoError(t, users.Create(ctx, patient))
 medicines := sqlite.NewMedicineRepository(db)
 med := &domainmedicine.Medicine{ID: "medicine-corrupt-time", Name: "Timestamp tablets", ExpirationDate: "2028-12-31", Quantity: 10, Unit: domainmedicine.UnitTablets}
 require.NoError(t, med.Validate())
 require.NoError(t, medicines.Create(ctx, med))
 repo := sqlite.NewMedicineRegimenRepository(db)
 regimen := &domainmedicine.Regimen{
  ID: "regimen-corrupt-time", MedicineID: med.ID, PatientUserID: patient.ID, CreatedByUserID: patient.ID,
  StartsOn: now.Format("2006-01-02"), DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
  Schedule: domainmedicine.RegimenSchedule{Times: []string{"08:00"}},
  DeliveryScope: domainmedicine.DeliveryScopePatient, Timezone: "UTC", Active: true,
 }
 require.NoError(t, repo.CreateRegimen(ctx, regimen))
 intake, err := repo.CreateOrGetIntake(ctx, &domainmedicine.Intake{RegimenID: regimen.ID, DueAt: now.Truncate(time.Minute)})
 require.NoError(t, err)

 _, err = db.ExecContext(ctx, "UPDATE medicine_regimens SET created_at = ? WHERE id = ?", "not-a-timestamp", regimen.ID)
 require.NoError(t, err)
 _, err = repo.GetRegimen(ctx, regimen.ID)
 require.ErrorContains(t, err, "created_at")

 _, err = db.ExecContext(ctx, "UPDATE medicine_regimens SET created_at = ? WHERE id = ?", now.Format(time.RFC3339Nano), regimen.ID)
 require.NoError(t, err)
 _, err = db.ExecContext(ctx, "UPDATE medicine_intakes SET due_at = ? WHERE id = ?", "not-a-timestamp", intake.ID)
 require.NoError(t, err)
 _, err = repo.GetIntake(ctx, intake.ID)
 require.ErrorContains(t, err, "due_at")

 _, err = db.ExecContext(ctx, "UPDATE medicine_intakes SET due_at = ?, confirmed_at = ? WHERE id = ?",
  now.Format(time.RFC3339Nano), "not-a-timestamp", intake.ID)
 require.NoError(t, err)
 _, err = repo.GetIntake(ctx, intake.ID)
 require.ErrorContains(t, err, "confirmed_at")
}
