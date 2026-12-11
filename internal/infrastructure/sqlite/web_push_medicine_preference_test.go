package sqlite_test

import (
	"context"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/notification"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
)

func TestWebPushRepository_MedicineIntakePreferenceFiltersRecipients(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
	if err != nil { t.Fatalf("open DB: %v", err) }
	defer db.Close()
	if err := sqlite.Migrate(ctx, db); err != nil { t.Fatalf("migrate DB: %v", err) }
	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role) VALUES
		('intake-user', 'intake-user', 'hash', 'viewer'),
		('family-user', 'family-user', 'hash', 'viewer')
	`); err != nil { t.Fatalf("insert users: %v", err) }

	repo := sqlite.NewWebPushRepository(db)
	if err := repo.RegisterWebPushSubscription(ctx, &notification.WebPushSubscription{
		ID: "subscription-intake", UserID: "intake-user",
		Endpoint: "https://fcm.googleapis.com/fcm/send/intake-user",
		P256DH: "p256dh", Auth: "auth", Locale: "it",
	}); err != nil { t.Fatalf("register assignee subscription: %v", err) }
	if err := repo.RegisterWebPushSubscription(ctx, &notification.WebPushSubscription{
		ID: "subscription-family", UserID: "family-user",
		Endpoint: "https://fcm.googleapis.com/fcm/send/family-user",
		P256DH: "p256dh", Auth: "auth", Locale: "en",
	}); err != nil { t.Fatalf("register family subscription: %v", err) }

	assigneePreferences, err := repo.GetWebPushPreferences(ctx, "intake-user")
	if err != nil || !assigneePreferences.MedicineIntakeAlerts {
		t.Fatalf("new subscription should enable intake reminders by default: %+v err=%v", assigneePreferences, err)
	}
	familyPreferences, err := repo.GetWebPushPreferences(ctx, "family-user")
	if err != nil { t.Fatalf("read family preferences: %v", err) }
	familyPreferences.MedicineIntakeAlerts = false
	if err := repo.SaveWebPushPreferences(ctx, "family-user", familyPreferences); err != nil {
		t.Fatalf("disable family intake reminder preference: %v", err)
	}

	subs, err := repo.ListWebPushRecipients(ctx, "medicine_intake_alerts")
	if err != nil { t.Fatalf("list medicine intake recipients: %v", err) }
	if len(subs) != 1 || subs[0].UserID != "intake-user" {
		t.Fatalf("only subscribed users with intake preference enabled should receive pushes: %+v", subs)
	}
	updated, err := repo.GetWebPushPreferences(ctx, "family-user")
	if err != nil || updated.MedicineIntakeAlerts {
		t.Fatalf("disabled intake preference was not persisted: %+v err=%v", updated, err)
	}

	// Saving unrelated preferences must not reset the new category.
	updated.TaskAlerts = !updated.TaskAlerts
	if err := repo.SaveWebPushPreferences(ctx, "family-user", updated); err != nil { t.Fatalf("save unrelated preference: %v", err) }
	again, err := repo.GetWebPushPreferences(ctx, "family-user")
	if err != nil || again.MedicineIntakeAlerts {
		t.Fatalf("saving another preference re-enabled medicine alerts: %+v err=%v", again, err)
	}
	_ = time.Second
}
