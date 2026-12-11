package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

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
