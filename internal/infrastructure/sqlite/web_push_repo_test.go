package sqlite_test
import (
 "context"
 "testing"
 "time"
 domainnotification "github.com/domus-hub/domus/internal/domain/notification"
 "github.com/domus-hub/domus/internal/domain/user"
 "github.com/domus-hub/domus/internal/infrastructure/config"
 "github.com/domus-hub/domus/internal/infrastructure/sqlite"
 "github.com/stretchr/testify/require"
)
func TestMedicineIntakePushPreferencePersistsAndFiltersRecipients(t *testing.T) {
 ctx := context.Background()
 db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
 require.NoError(t, err)
 defer db.Close()
 require.NoError(t, sqlite.Migrate(ctx, db))
 users := sqlite.NewUserRepository(db)
 now := time.Now().UTC()
 members := []*user.User{
  {ID: "push-intake-on", Username: "push-intake-on", PasswordHash: "test-hash", Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now},
  {ID: "push-intake-off", Username: "push-intake-off", PasswordHash: "test-hash", Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now},
 }
 for _, member := range members { require.NoError(t, users.Create(ctx, member)) }
 repo := sqlite.NewWebPushRepository(db)
 for i, member := range members {
  require.NoError(t, repo.RegisterWebPushSubscription(ctx, &domainnotification.WebPushSubscription{
   UserID: member.ID, Endpoint: "https://fcm.googleapis.com/fcm/send/intake-test-" + string(rune('a'+i)),
   P256DH: "test-key", Auth: "test-auth", Locale: "it",
  }))
 }
 enabled, err := repo.GetWebPushPreferences(ctx, members[0].ID)
 require.NoError(t, err)
 require.True(t, enabled.MedicineIntakeAlerts)
 enabled.MedicineIntakeAlerts = false
 require.NoError(t, repo.SaveWebPushPreferences(ctx, members[0].ID, enabled))
 saved, err := repo.GetWebPushPreferences(ctx, members[0].ID)
 require.NoError(t, err)
 require.False(t, saved.MedicineIntakeAlerts)
 recipients, err := repo.ListWebPushRecipients(ctx, "medicine_intake_alerts")
 require.NoError(t, err)
 require.Len(t, recipients, 1)
 require.Equal(t, members[1].ID, recipients[0].UserID)
}
