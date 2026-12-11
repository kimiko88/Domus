package notification

import (
	"context"
	"sync"
	"testing"
	"time"

	domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
	domainnotification "github.com/domus-hub/domus/internal/domain/notification"
	domainuser "github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/require"
)

type medicineSchedulerPushRepo struct {
	mu sync.Mutex
	preferences map[string]domainnotification.WebPushPreferences
	attempts map[string]int
}

func (r *medicineSchedulerPushRepo) RegisterWebPushSubscription(context.Context, *domainnotification.WebPushSubscription) error { return nil }
func (r *medicineSchedulerPushRepo) DeleteWebPushSubscription(context.Context, string, string) error { return nil }
func (r *medicineSchedulerPushRepo) ListWebPushSubscriptions(context.Context, string) ([]domainnotification.WebPushSubscription, error) {
	// No network delivery is needed: the test verifies which accounts reach the
	// durable idempotency claim. An empty subscription list releases the claim.
	return nil, nil
}
func (r *medicineSchedulerPushRepo) GetWebPushPreferences(_ context.Context, userID string) (domainnotification.WebPushPreferences, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if value, ok := r.preferences[userID]; ok {
		return value, nil
	}
	return domainnotification.DefaultWebPushPreferences(), nil
}
func (r *medicineSchedulerPushRepo) SaveWebPushPreferences(_ context.Context, userID string, preferences domainnotification.WebPushPreferences) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.preferences[userID] = preferences
	return nil
}
func (r *medicineSchedulerPushRepo) ListWebPushRecipients(context.Context, string) ([]domainnotification.WebPushSubscription, error) {
	return nil, nil
}
func (r *medicineSchedulerPushRepo) ClaimWebPushDelivery(_ context.Context, userID, _ string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts[userID]++
	return true, nil
}
func (r *medicineSchedulerPushRepo) ReleaseWebPushDelivery(context.Context, string, string) error { return nil }

func TestMedicineRegimenSchedulerHonorsIndividualFamilyPushPreferences(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))

	now := time.Date(2026, 12, 11, 7, 2, 0, 0, time.FixedZone("CET", 60*60))
	members := []*domainuser.User{
		{ID: "dose-patient", Username: "dose-patient", PasswordHash: "test-hash", Role: domainuser.RoleKid, Enabled: true, CreatedAt: now, UpdatedAt: now},
		{ID: "family-opted-in", Username: "family-opted-in", PasswordHash: "test-hash", Role: domainuser.RoleViewer, Enabled: true, CreatedAt: now, UpdatedAt: now},
		{ID: "family-opted-out", Username: "family-opted-out", PasswordHash: "test-hash", Role: domainuser.RoleViewer, Enabled: true, CreatedAt: now, UpdatedAt: now},
		{ID: "family-disabled", Username: "family-disabled", PasswordHash: "test-hash", Role: domainuser.RoleViewer, Enabled: false, CreatedAt: now, UpdatedAt: now},
		{ID: "family-guest", Username: "family-guest", PasswordHash: "test-hash", Role: domainuser.RoleGuest, Enabled: true, IsGuest: true, CreatedAt: now, UpdatedAt: now},
	}
	users := sqlite.NewUserRepository(db)
	for _, member := range members {
		require.NoError(t, users.Create(ctx, member))
	}

	medicines := sqlite.NewMedicineRepository(db)
	medicine := &domainmedicine.Medicine{ID: "family-dose-medicine", Name: "Family dose tablets", ExpirationDate: "2028-12-31", Quantity: 20, Unit: domainmedicine.UnitTablets}
	require.NoError(t, medicine.Validate())
	require.NoError(t, medicines.Create(ctx, medicine))

	regimens := sqlite.NewMedicineRegimenRepository(db)
	householdRegimen := &domainmedicine.Regimen{
		ID: "family-household-regimen", MedicineID: medicine.ID, PatientUserID: "dose-patient", CreatedByUserID: "dose-admin",
		StartsOn: "2026-12-11", DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
		Schedule: domainmedicine.RegimenSchedule{Times: []string{"08:00"}},
		DeliveryScope: domainmedicine.DeliveryScopeHousehold, Timezone: "Europe/Rome", Active: true,
	}
	patientOnlyRegimen := &domainmedicine.Regimen{
		ID: "family-private-regimen", MedicineID: medicine.ID, PatientUserID: "dose-patient", CreatedByUserID: "dose-admin",
		StartsOn: "2026-12-11", DoseAmount: 1, DoseUnit: domainmedicine.UnitTablets,
		Schedule: domainmedicine.RegimenSchedule{Times: []string{"08:01"}},
		DeliveryScope: domainmedicine.DeliveryScopePatient, Timezone: "Europe/Rome", Active: true,
	}
	require.NoError(t, regimens.CreateRegimen(ctx, householdRegimen))
	require.NoError(t, regimens.CreateRegimen(ctx, patientOnlyRegimen))

	preferences := make(map[string]domainnotification.WebPushPreferences)
	preferences["family-opted-out"] = domainnotification.DefaultWebPushPreferences()
	muted := preferences["family-opted-out"]
	muted.MedicineIntakeAlerts = false
	preferences["family-opted-out"] = muted
	pushRepo := &medicineSchedulerPushRepo{preferences: preferences, attempts: make(map[string]int)}
	push := NewWebPushService(pushRepo, WebPushConfig{
		PublicKey: "test-public-key",
		PrivateKey: "test-private-key",
		Subject: "mailto:domus@example.com",
	}, nil)
	require.True(t, push.Enabled())

	location, err := time.LoadLocation("Europe/Rome")
	require.NoError(t, err)
	scheduler := NewMedicineRegimenScheduler(regimens, users, push, time.Minute, nil)
	require.NoError(t, scheduler.Check(ctx, time.Date(2026, 12, 11, 8, 2, 0, 0, location)))

	pushRepo.mu.Lock()
	defer pushRepo.mu.Unlock()
	require.Equal(t, 2, pushRepo.attempts["dose-patient"], "the patient receives both household and patient-only reminders")
	require.Equal(t, 1, pushRepo.attempts["family-opted-in"], "an opted-in household member receives only the shared reminder")
	require.Zero(t, pushRepo.attempts["family-opted-out"], "a household member can opt out of medicine intake alerts")
	require.Zero(t, pushRepo.attempts["family-disabled"], "disabled accounts must not receive reminders")
	require.Zero(t, pushRepo.attempts["family-guest"], "guest accounts must not receive medicine reminders")
}
