package backup_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/backup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestScheduler_RunOnceAndSelectiveRestore(t *testing.T) {
	tempDir := t.TempDir()

	dbFile := makeTempDB(t)

	configFile := filepath.Join(tempDir, "domus.toml")
	require.NoError(t, os.WriteFile(configFile, []byte("port = 8080\nname = 'TestDomus'"), 0644))

	backupDir := filepath.Join(tempDir, "backups")
	require.NoError(t, os.MkdirAll(backupDir, 0755))

	offsiteDir := filepath.Join(tempDir, "nas_share")
	require.NoError(t, os.MkdirAll(offsiteDir, 0755))

	service := backup.NewService()

	cfg := backup.SchedulerConfig{
		Enabled:       true,
		Interval:      1 * time.Hour,
		DBPath:        dbFile,
		ConfigPath:    configFile,
		OutputDir:     backupDir,
		Passphrase:    "SecretMasterPassphrase123!",
		RetentionDays: 3,
		Offsite: &backup.OffsiteDestination{
			Type: backup.DestLocalPath,
			Path: offsiteDir,
		},
	}

	scheduler := backup.NewScheduler(service, cfg, nil, nil)
	ctx := context.Background()

	// 1. Run scheduled backup
	res, err := scheduler.RunOnce(ctx)
	require.NoError(t, err)
	assert.True(t, res.Encrypted)
	assert.FileExists(t, res.FilePath)

	// Verify offsite export
	exportedFile := filepath.Join(offsiteDir, filepath.Base(res.FilePath))
	assert.FileExists(t, exportedFile)

	// 2. Selective restore test: restore ONLY domus.db
	restoreDir := filepath.Join(tempDir, "restored_db_only")
	require.NoError(t, service.Restore(backup.RestoreOptions{
		ArchivePath:    res.FilePath,
		OutputDir:      restoreDir,
		Passphrase:     "SecretMasterPassphrase123!",
		SelectiveFiles: []string{"domus.db"},
	}))

	assert.FileExists(t, filepath.Join(restoreDir, "domus.db"))
	assert.NoFileExists(t, filepath.Join(restoreDir, "domus.toml"))

	restoredDB, err := sql.Open("sqlite", filepath.Join(restoreDir, "domus.db"))
	require.NoError(t, err)
	defer restoredDB.Close()

	var value string
	require.NoError(t, restoredDB.QueryRow("SELECT value FROM backup_test_data WHERE id = 1").Scan(&value))
	assert.Equal(t, "domus", value)
}

func TestScheduler_RunOnceReturnsOffsiteExportError(t *testing.T) {
	tempDir := t.TempDir()
	dbFile := makeTempDB(t)
	configFile := filepath.Join(tempDir, "domus.toml")
	require.NoError(t, os.WriteFile(configFile, []byte("port = 8080\nname = 'TestDomus'"), 0644))

	backupDir := filepath.Join(tempDir, "backups")
	require.NoError(t, os.MkdirAll(backupDir, 0755))
	offsiteTarget := filepath.Join(tempDir, "not-a-directory")
	require.NoError(t, os.WriteFile(offsiteTarget, []byte("occupied"), 0600))

	scheduler := backup.NewScheduler(backup.NewService(), backup.SchedulerConfig{
		Enabled:    true,
		DBPath:     dbFile,
		ConfigPath: configFile,
		OutputDir:  backupDir,
		Passphrase: "SecretMasterPassphrase123!",
		Offsite: &backup.OffsiteDestination{
			Type: backup.DestLocalPath,
			Path: offsiteTarget,
		},
	}, nil, nil)

	_, err := scheduler.RunOnce(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "offsite backup export failed")
}
