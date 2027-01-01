package sqlite_test

import (
	"context"
	"errors"
	"testing"

	domain "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
)

func setupMedicineTherapyRepo(t *testing.T) (*sqlite.MedicineTherapyRepository, *sqlite.MedicineRepository, func()) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
	if err != nil { t.Fatalf("open DB: %v", err) }
	if err := sqlite.Migrate(ctx, db); err != nil { db.Close(); t.Fatalf("migrate DB: %v", err) }
	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role) VALUES
		('user-maria', 'maria', 'test-hash', 'viewer'),
		('user-papa', 'papa', 'test-hash', 'admin')
	`); err != nil { db.Close(); t.Fatalf("insert users: %v", err) }
	medicines := sqlite.NewMedicineRepository(db)
	if err := medicines.Create(ctx, &domain.Medicine{
		ID: "med-therapy-test", Name: "Farmaco di prova", ExpirationDate: "2028-12-31",
		EffectiveExpirationDate: "2028-12-31", Quantity: 30, Unit: domain.UnitTablets,
		Location: domain.LocationBathroomCabinet,
	}); err != nil { db.Close(); t.Fatalf("create medicine: %v", err) }
	return sqlite.NewMedicineTherapyRepository(db), medicines, func() { _ = db.Close() }
}

func TestMedicineTherapyRepository_PersistsPlanAndDoseOutcome(t *testing.T) {
	ctx := context.Background()
	repo, _, cleanup := setupMedicineTherapyRepo(t)
	defer cleanup()

	therapy := &domain.Therapy{
		MedicineID: "med-therapy-test", AssignedUserID: "user-maria",
		Dose: "1 compressa", Instructions: "Dopo colazione",
		Times: []string{"20:00", "08:00"}, StartDate: "2026-12-11",
		EndDate: "2026-12-18", NotifyFamily: true, Active: true, CreatedBy: "user-papa",
	}
	if err := repo.SaveTherapy(ctx, therapy); err != nil { t.Fatalf("save therapy: %v", err) }
	if therapy.ID == "" { t.Fatal("repository did not assign a therapy ID") }

	saved, err := repo.GetTherapy(ctx, therapy.ID)
	if err != nil { t.Fatalf("get therapy: %v", err) }
	if saved.AssignedUserID != "user-maria" || saved.AssignedName != "maria" || !saved.NotifyFamily {
		t.Fatalf("therapy assignment/notification mode not persisted: %+v", saved)
	}
	if saved.Times[0] != "08:00" || saved.Times[1] != "20:00" {
		t.Fatalf("therapy times were not normalized: %v", saved.Times)
	}

	active, err := repo.ListActiveTherapies(ctx, "2026-12-15")
	if err != nil || len(active) != 1 { t.Fatalf("list active therapies: count=%d err=%v", len(active), err) }
	active, err = repo.ListActiveTherapies(ctx, "2026-12-19")
	if err != nil || len(active) != 0 { t.Fatalf("therapy should be outside its date range: count=%d err=%v", len(active), err) }

	intake, created, err := repo.CreateIntakeIfAbsent(ctx, therapy.ID, "2026-12-15", "08:00")
	if err != nil || !created { t.Fatalf("create intake: created=%v err=%v", created, err) }
	repeated, created, err := repo.CreateIntakeIfAbsent(ctx, therapy.ID, "2026-12-15", "08:00")
	if err != nil || created || repeated.ID != intake.ID {
		t.Fatalf("duplicate intake should reuse same record: record=%+v created=%v err=%v", repeated, created, err)
	}

	resolved, err := repo.ResolveIntake(ctx, intake.ID, domain.IntakeTaken, "user-maria")
	if err != nil { t.Fatalf("resolve intake: %v", err) }
	if resolved.Status != domain.IntakeTaken || resolved.HandledByUserID != "user-maria" || resolved.HandledAt == nil {
		t.Fatalf("intake outcome was not recorded: %+v", resolved)
	}
	if _, err := repo.ResolveIntake(ctx, intake.ID, domain.IntakeNotTaken, "user-maria"); !errors.Is(err, domain.ErrIntakeAlreadyResolved) {
		t.Fatalf("expected duplicate resolution conflict, got %v", err)
	}
}

func TestMedicineTherapyRepository_ResolvesTakenDoseAndDeductsStockAtomically(t *testing.T) {
	ctx := context.Background()
	repo, medicines, cleanup := setupMedicineTherapyRepo(t)
	defer cleanup()

	therapy := &domain.Therapy{
		MedicineID: "med-therapy-test", AssignedUserID: "user-maria",
		Dose: "1 compressa", DoseQuantity: 1, DoseUnit: domain.UnitTablets,
		Times: []string{"08:00"}, StartDate: "2026-12-11", EndDate: "2026-12-18", Active: true,
	}
	if err := repo.SaveTherapy(ctx, therapy); err != nil { t.Fatalf("save therapy: %v", err) }
	intake, _, err := repo.CreateIntakeIfAbsent(ctx, therapy.ID, "2026-12-15", "08:00")
	if err != nil { t.Fatalf("create intake: %v", err) }

	result, err := repo.ResolveIntakeWithInventory(ctx, therapy.ID, intake.ID, domain.IntakeTaken, "user-maria", 1, domain.UnitTablets)
	if err != nil { t.Fatalf("resolve taken intake: %v", err) }
	if result.Intake.Status != domain.IntakeTaken || result.Medicine.Quantity != 29 || result.Medicine.Unit != domain.UnitTablets {
		t.Fatalf("unexpected atomic result: %+v", result)
	}
	stored, err := medicines.GetByID(ctx, "med-therapy-test")
	if err != nil || stored.Quantity != 29 { t.Fatalf("expected persisted inventory quantity 29, got %+v err=%v", stored, err) }

	if _, err := repo.ResolveIntakeWithInventory(ctx, therapy.ID, intake.ID, domain.IntakeTaken, "user-maria", 1, domain.UnitTablets); !errors.Is(err, domain.ErrIntakeAlreadyResolved) {
		t.Fatalf("expected duplicate intake conflict, got %v", err)
	}
	stored, err = medicines.GetByID(ctx, "med-therapy-test")
	if err != nil || stored.Quantity != 29 { t.Fatalf("duplicate acknowledgement must not deduct again: quantity=%v err=%v", stored.Quantity, err) }
}

func TestMedicineTherapyRepository_InsufficientStockRollsBackIntake(t *testing.T) {
	ctx := context.Background()
	repo, medicines, cleanup := setupMedicineTherapyRepo(t)
	defer cleanup()

	med, err := medicines.GetByID(ctx, "med-therapy-test")
	if err != nil { t.Fatal(err) }
	med.Quantity = 0.5
	if err := medicines.Update(ctx, med); err != nil { t.Fatal(err) }

	therapy := &domain.Therapy{
		MedicineID: med.ID, AssignedUserID: "user-maria",
		Dose: "1 compressa", DoseQuantity: 1, DoseUnit: domain.UnitTablets,
		Times: []string{"08:00"}, StartDate: "2026-12-11", EndDate: "2026-12-18", Active: true,
	}
	if err := repo.SaveTherapy(ctx, therapy); err != nil { t.Fatal(err) }
	intake, _, err := repo.CreateIntakeIfAbsent(ctx, therapy.ID, "2026-12-15", "08:00")
	if err != nil { t.Fatal(err) }

	if _, err := repo.ResolveIntakeWithInventory(ctx, therapy.ID, intake.ID, domain.IntakeTaken, "user-maria", 1, domain.UnitTablets); !errors.Is(err, domain.ErrInsufficientInventory) {
		t.Fatalf("expected insufficient inventory error, got %v", err)
	}
	storedIntake, err := repo.GetIntake(ctx, intake.ID)
	if err != nil || storedIntake.Status != domain.IntakePending {
		t.Fatalf("failed deduction must leave intake pending: %+v err=%v", storedIntake, err)
	}
	storedMedicine, err := medicines.GetByID(ctx, med.ID)
	if err != nil || storedMedicine.Quantity != 0.5 {
		t.Fatalf("failed deduction must preserve stock: %+v err=%v", storedMedicine, err)
	}
}

func TestMedicineTherapyRepository_RejectsDoseUnitMismatchWithoutMutation(t *testing.T) {
	ctx := context.Background()
	repo, medicines, cleanup := setupMedicineTherapyRepo(t)
	defer cleanup()
	therapy := &domain.Therapy{
		MedicineID: "med-therapy-test", AssignedUserID: "user-maria",
		Dose: "5 ml", DoseQuantity: 5, DoseUnit: domain.UnitMl,
		Times: []string{"08:00"}, StartDate: "2026-12-11", EndDate: "2026-12-18", Active: true,
	}
	if err := repo.SaveTherapy(ctx, therapy); err != nil { t.Fatal(err) }
	intake, _, err := repo.CreateIntakeIfAbsent(ctx, therapy.ID, "2026-12-15", "08:00")
	if err != nil { t.Fatal(err) }
	if _, err := repo.ResolveIntakeWithInventory(ctx, therapy.ID, intake.ID, domain.IntakeTaken, "user-maria", 5, domain.UnitMl); !errors.Is(err, domain.ErrDoseUnitMismatch) {
		t.Fatalf("expected unit mismatch, got %v", err)
	}
	storedIntake, _ := repo.GetIntake(ctx, intake.ID)
	storedMedicine, _ := medicines.GetByID(ctx, "med-therapy-test")
	if storedIntake.Status != domain.IntakePending || storedMedicine.Quantity != 30 {
		t.Fatalf("unit mismatch must not mutate intake or stock: intake=%+v medicine=%+v", storedIntake, storedMedicine)
	}
}

func TestMedicineTherapyRepository_DeleteCascadesDoseHistory(t *testing.T) {
	ctx := context.Background()
	repo, _, cleanup := setupMedicineTherapyRepo(t)
	defer cleanup()
	therapy := &domain.Therapy{
		MedicineID: "med-therapy-test", AssignedUserID: "user-maria", Dose: "1 dose",
		Times: []string{"09:00"}, StartDate: "2026-12-11", EndDate: "2026-12-12", Active: true,
	}
	if err := repo.SaveTherapy(ctx, therapy); err != nil { t.Fatalf("save therapy: %v", err) }
	intake, _, err := repo.CreateIntakeIfAbsent(ctx, therapy.ID, "2026-12-11", "09:00")
	if err != nil { t.Fatalf("create intake: %v", err) }
	if err := repo.DeleteTherapy(ctx, therapy.ID); err != nil { t.Fatalf("delete therapy: %v", err) }
	if _, err := repo.GetIntake(ctx, intake.ID); !errors.Is(err, domain.ErrIntakeNotFound) {
		t.Fatalf("dose history should be deleted with its therapy, got %v", err)
	}
}
