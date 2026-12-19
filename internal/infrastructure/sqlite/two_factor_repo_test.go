package sqlite_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	domauth "github.com/domus-hub/domus/internal/domain/auth"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConsumeBackupCodeIsOneTime(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: filepath.Join(t.TempDir(), "two_factor.db"), WALMode: true,
		BusyTimeoutMs: 5000, MaxOpenConns: 1,
	})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))

	repos := sqlite.NewRepositories(db)
	now := time.Now().UTC()
	require.NoError(t, repos.Users.Create(ctx, &user.User{
		ID: "user-1", Username: "two_factor_user", PasswordHash: "test-hash",
		Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now,
	}))
	cipher, _ := crypto.NewEnvelopeCipher(make([]byte, 32))
	repo := sqlite.NewTwoFactorRepository(db).WithCipher(cipher)
	require.NoError(t, repo.Save(ctx, &domauth.TwoFactorConfig{
		UserID: "user-1", Secret: "JBSWY3DPEHPK3PXP", IsEnabled: true,
		BackupCodes: []string{"ABCD-EFGH", "JKLM-NPQR"},
	}))
	consumed, err := repo.ConsumeBackupCode(ctx, "user-1", " abcd-efgh ")
	require.NoError(t, err)
	require.True(t, consumed)
	consumed, err = repo.ConsumeBackupCode(ctx, "user-1", "ABCD-EFGH")
	require.NoError(t, err)
	require.False(t, consumed)
	cfg, err := repo.Get(ctx, "user-1")
	require.NoError(t, err)
	require.Equal(t, []string{"JKLM-NPQR"}, cfg.BackupCodes)
	require.WithinDuration(t, time.Now(), cfg.UpdatedAt, time.Minute)
}

func TestBannedIPCountsConcurrentFailuresAtomically(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: filepath.Join(t.TempDir(), "banned_ip.db"), WALMode: true,
		BusyTimeoutMs: 10000, MaxOpenConns: 1,
	})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))

	repo := sqlite.NewBannedIPRepository(db)
	const attempts = 32
	var wg sync.WaitGroup
	errCh := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, callErr := repo.RecordFailedAttempt(ctx, "192.0.2.10", 5, 15*time.Minute)
			errCh <- callErr
		}()
	}
	wg.Wait()
	close(errCh)
	for callErr := range errCh {
		require.NoError(t, callErr)
	}

	record, err := repo.Get(ctx, "192.0.2.10")
	require.NoError(t, err)
	require.NotNil(t, record)
	require.Equal(t, attempts, record.FailedAttempts)
	require.True(t, record.IsBanned())
}

// SEC-12: a TOTP step can be claimed exactly once (anti-replay).
func TestClaimTOTPStepIsOneTime(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "totp.db"), WALMode: true, BusyTimeoutMs: 5000, MaxOpenConns: 1})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))
	now := time.Now().UTC()
	require.NoError(t, sqlite.NewRepositories(db).Users.Create(ctx, &user.User{ID: "user-1", Username: "totp_user", PasswordHash: "x", Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now}))
	cipher, _ := crypto.NewEnvelopeCipher(make([]byte, 32))
	repo := sqlite.NewTwoFactorRepository(db).WithCipher(cipher)
	require.NoError(t, repo.Save(ctx, &domauth.TwoFactorConfig{UserID: "user-1", Secret: "JBSWY3DPEHPK3PXP", IsEnabled: true}))
	claimed, err := repo.ClaimTOTPStep(ctx, "user-1", 100)
	require.NoError(t, err)
	assert.True(t, claimed)
	claimed, err = repo.ClaimTOTPStep(ctx, "user-1", 100)
	require.NoError(t, err)
	assert.False(t, claimed, "replayed step must be rejected")
	claimed, err = repo.ClaimTOTPStep(ctx, "user-1", 99)
	require.NoError(t, err)
	assert.False(t, claimed, "older step must be rejected")
	claimed, err = repo.ClaimTOTPStep(ctx, "user-1", 101)
	require.NoError(t, err)
	assert.True(t, claimed)
}

func TestTOTPSecretsEncryptedAndLegacyMigrated(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "totp-enc.db"), WALMode: true, BusyTimeoutMs: 5000, MaxOpenConns: 1})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))
	now := time.Now().UTC()
	require.NoError(t, sqlite.NewRepositories(db).Users.Create(ctx, &user.User{ID: "u1", Username: "u1", PasswordHash: "x", Role: user.RoleAdmin, Enabled: true, CreatedAt: now, UpdatedAt: now}))
	_, err = db.Exec(`INSERT INTO user_two_factor(user_id,secret,is_enabled,backup_codes,created_at,updated_at) VALUES('u1','LEGACYSECRET',1,'["CODE-1"]',?,?)`, now.Format(time.RFC3339), now.Format(time.RFC3339))
	require.NoError(t, err)
	cipher, _ := crypto.NewEnvelopeCipher(make([]byte, 32))
	repo := sqlite.NewTwoFactorRepository(db).WithCipher(cipher)
	require.NoError(t, repo.MigrateLegacySecrets(ctx))
	require.NoError(t, repo.MigrateLegacySecrets(ctx))
	var rawSecret, rawCodes string
	require.NoError(t, db.QueryRow(`SELECT secret,backup_codes FROM user_two_factor WHERE user_id='u1'`).Scan(&rawSecret, &rawCodes))
	require.NotContains(t, rawSecret, "LEGACYSECRET")
	require.NotContains(t, rawCodes, "CODE-1")
	cfg, err := repo.Get(ctx, "u1")
	require.NoError(t, err)
	require.Equal(t, "LEGACYSECRET", cfg.Secret)
	require.Equal(t, []string{"CODE-1"}, cfg.BackupCodes)
	require.Error(t, sqlite.NewTwoFactorRepository(db).Save(ctx, &domauth.TwoFactorConfig{UserID: "u1", Secret: "X"}))
}
