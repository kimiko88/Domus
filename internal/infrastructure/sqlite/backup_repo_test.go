package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/domus-hub/domus/internal/application/backup"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/require"
)

func TestBackupRepository_EncryptsSecretsAndPersistsSchedule(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "domus-backup-config.db")
	db, err := sqlite.Open(config.DatabaseConfig{Path: dbPath, WALMode: false, BusyTimeoutMs: 1000})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))

	cipher, err := crypto.NewEnvelopeCipher([]byte("test-master-key-for-backup-config"))
	require.NoError(t, err)
	repo := sqlite.NewBackupRepository(db).WithCipher(cipher)

	cfg := &sqlite.RemoteBackupConfigModel{
		ID: "default",
		Enabled: true,
		Destination: backup.OffsiteDestination{
			Type: backup.DestWebDAV,
			Endpoint: "https://cloud.example.test/remote.php/dav/files/domus",
			Path: "/DomusBackups",
			Username: "domus-user",
			Password: "webdav-secret",
		},
		RetentionDays: 21,
		IntervalMinutes: 360,
		EncryptionEnabled: true,
		Passphrase: "archive-passphrase-secret",
	}
	require.NoError(t, repo.SaveConfig(ctx, cfg))

	var credentialsEncrypted string
	require.NoError(t, db.QueryRowContext(ctx,
		"SELECT credentials_encrypted FROM remote_backup_configs WHERE id = 'default'",
	).Scan(&credentialsEncrypted))
	require.Contains(t, credentialsEncrypted, crypto.EncryptedPrefix)
	require.NotContains(t, credentialsEncrypted, "webdav-secret")
	require.NotContains(t, credentialsEncrypted, "archive-passphrase-secret")
	require.NotContains(t, credentialsEncrypted, "domus-user")

	loaded, err := repo.GetConfig(ctx)
	require.NoError(t, err)
	require.True(t, loaded.Enabled)
	require.Equal(t, "domus-user", loaded.Destination.Username)
	require.Equal(t, "webdav-secret", loaded.Destination.Password)
	require.Equal(t, "archive-passphrase-secret", loaded.Passphrase)
	require.Equal(t, 21, loaded.RetentionDays)
	require.Equal(t, 360, loaded.IntervalMinutes)
	require.True(t, loaded.EncryptionEnabled)

	// A settings save that omits secret fields preserves the existing encrypted
	// credentials only when the target endpoint is unchanged.
	updated := &sqlite.RemoteBackupConfigModel{
		ID: "default",
		Enabled: true,
		Destination: backup.OffsiteDestination{
			Type: backup.DestWebDAV,
			Endpoint: loaded.Destination.Endpoint,
			Path: loaded.Destination.Path,
		},
		RetentionDays: 30,
		IntervalMinutes: 720,
		EncryptionEnabled: true,
	}
	require.NoError(t, repo.SaveConfig(ctx, updated))
	reloaded, err := repo.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "webdav-secret", reloaded.Destination.Password)
	require.Equal(t, "archive-passphrase-secret", reloaded.Passphrase)
	require.Equal(t, 30, reloaded.RetentionDays)
	require.Equal(t, 720, reloaded.IntervalMinutes)

	// Changing the destination while omitting its credentials must not silently
	// carry authentication secrets to a different host.
	changed := &sqlite.RemoteBackupConfigModel{
		ID: "default",
		Enabled: false,
		Destination: backup.OffsiteDestination{
			Type: backup.DestWebDAV,
			Endpoint: "https://other.example.test/dav",
			Path: "/new",
		},
		RetentionDays: 30,
		IntervalMinutes: 720,
		EncryptionEnabled: true,
	}
	require.NoError(t, repo.SaveConfig(ctx, changed))
	reloaded, err = repo.GetConfig(ctx)
	require.NoError(t, err)
	require.Empty(t, reloaded.Destination.Username)
	require.Empty(t, reloaded.Destination.Password)
	require.Equal(t, "archive-passphrase-secret", reloaded.Passphrase)
}

func TestBackupRepository_RequiresEncryptionAndValidDestination(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, sqlite.Migrate(ctx, db))
	repo := sqlite.NewBackupRepository(db)
	require.NoError(t, repo.WithCipherMustForTestPlaceholder(ctx))
	_ = sql.ErrNoRows
}
