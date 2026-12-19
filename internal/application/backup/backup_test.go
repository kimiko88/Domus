// Package backup — TDD RED: backup and restore use case tests.
package backup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/backup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// ─── helpers ──────────────────────────────────────────────────────────────────

func makeTempDB(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "domus.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE backup_test_data (id INTEGER PRIMARY KEY, value TEXT NOT NULL);
		INSERT INTO backup_test_data (value) VALUES ('domus');`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return dbPath
}

func makeTempConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "domus.toml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(content), 0o600))
	return cfgPath
}

// ─── tests ────────────────────────────────────────────────────────────────────

func TestCreateBackup_PlainArchiveContainsDBAndConfig(t *testing.T) {
	dbPath := makeTempDB(t)
	cfgPath := makeTempConfig(t, `[server]\nport = 8080`)
	outDir := t.TempDir()

	svc := backup.NewService()
	result, err := svc.Create(backup.CreateOptions{
		DBPath:     dbPath,
		ConfigPath: cfgPath,
		OutputDir:  outDir,
		Passphrase: "", // plain (no encryption)
	})
	require.NoError(t, err)
	assert.FileExists(t, result.FilePath)
	assert.True(t, strings.HasSuffix(result.FilePath, ".tar.gz"))
	assert.Greater(t, result.SizeBytes, int64(0))

	// Verify archive contents
	names := listTarGzFiles(t, result.FilePath)
	assert.Contains(t, names, "domus.db")
	assert.Contains(t, names, "domus.toml")
	assert.Contains(t, names, "backup_manifest.json")
}

func TestCreateBackup_EncryptedArchiveIsOpaque(t *testing.T) {
	dbPath := makeTempDB(t)
	cfgPath := makeTempConfig(t, `[server]\nport = 8080`)
	outDir := t.TempDir()

	svc := backup.NewService()
	result, err := svc.Create(backup.CreateOptions{
		DBPath:     dbPath,
		ConfigPath: cfgPath,
		OutputDir:  outDir,
		Passphrase: "strong-passphrase",
	})
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(result.FilePath, ".tar.gz.enc"))
	assert.True(t, result.Encrypted)

	// Encrypted file must not be a valid gzip
	f, err := os.Open(result.FilePath)
	require.NoError(t, err)
	defer f.Close()
	_, err = gzip.NewReader(f)
	assert.Error(t, err, "encrypted file must not be a plain gzip")
}

func TestRestoreBackup_PlainRoundTrip(t *testing.T) {
	dbPath := makeTempDB(t)
	cfgPath := makeTempConfig(t, `[server]\nport = 8080`)
	outDir := t.TempDir()

	svc := backup.NewService()
	result, err := svc.Create(backup.CreateOptions{
		DBPath: dbPath, ConfigPath: cfgPath, OutputDir: outDir,
	})
	require.NoError(t, err)

	restoreDir := t.TempDir()
	err = svc.Restore(backup.RestoreOptions{
		ArchivePath: result.FilePath,
		OutputDir:   restoreDir,
	})
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(restoreDir, "domus.db"))
	assert.FileExists(t, filepath.Join(restoreDir, "domus.toml"))
}

func TestRestoreBackup_EncryptedRoundTrip(t *testing.T) {
	dbPath := makeTempDB(t)
	cfgPath := makeTempConfig(t, `[server]\nport = 8080`)
	outDir := t.TempDir()

	svc := backup.NewService()
	result, err := svc.Create(backup.CreateOptions{
		DBPath: dbPath, ConfigPath: cfgPath, OutputDir: outDir, Passphrase: "my-passphrase-123",
	})
	require.NoError(t, err)

	restoreDir := t.TempDir()
	err = svc.Restore(backup.RestoreOptions{
		ArchivePath: result.FilePath,
		OutputDir:   restoreDir,
		Passphrase:  "my-passphrase-123",
	})
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(restoreDir, "domus.db"))
}

func TestRestoreBackup_WrongPassphraseFails(t *testing.T) {
	dbPath := makeTempDB(t)
	cfgPath := makeTempConfig(t, `[server]\nport = 8080`)
	outDir := t.TempDir()

	svc := backup.NewService()
	result, err := svc.Create(backup.CreateOptions{
		DBPath: dbPath, ConfigPath: cfgPath, OutputDir: outDir, Passphrase: "correct-passphrase",
	})
	require.NoError(t, err)

	restoreDir := t.TempDir()
	err = svc.Restore(backup.RestoreOptions{
		ArchivePath: result.FilePath,
		OutputDir:   restoreDir,
		Passphrase:  "wrong",
	})
	assert.Error(t, err)
}

func TestCreateBackup_ManifestHasTimestamp(t *testing.T) {
	dbPath := makeTempDB(t)
	cfgPath := makeTempConfig(t, "")
	outDir := t.TempDir()

	svc := backup.NewService()
	before := time.Now().UTC()
	result, err := svc.Create(backup.CreateOptions{DBPath: dbPath, ConfigPath: cfgPath, OutputDir: outDir})
	require.NoError(t, err)

	content := readTarGzFile(t, result.FilePath, "backup_manifest.json")
	assert.NotEmpty(t, content)
	assert.True(t, result.CreatedAt.After(before) || result.CreatedAt.Equal(before))
}

// ─── archive helpers ──────────────────────────────────────────────────────────

func listTarGzFiles(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()

	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	defer gz.Close()

	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		names = append(names, filepath.Base(hdr.Name))
	}
	return names
}

func readTarGzFile(t *testing.T, archivePath, name string) string {
	t.Helper()
	f, err := os.Open(archivePath)
	require.NoError(t, err)
	defer f.Close()

	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		if filepath.Base(hdr.Name) == name {
			var buf bytes.Buffer
			_, _ = io.Copy(&buf, tr)
			return buf.String()
		}
	}
	t.Fatalf("file %q not found in archive %q", name, archivePath)
	return ""
}

func TestVerifyArchive_ValidEncryptedAndUnencrypted(t *testing.T) {
	dbPath := makeTempDB(t)
	cfgPath := makeTempConfig(t, "")
	outDir := t.TempDir()
	svc := backup.NewService()

	// 1. Unencrypted archive
	resPlain, err := svc.Create(backup.CreateOptions{
		DBPath:     dbPath,
		ConfigPath: cfgPath,
		OutputDir:  outDir,
	})
	require.NoError(t, err)

	vPlain, err := svc.VerifyArchive(resPlain.FilePath, "")
	require.NoError(t, err)
	assert.True(t, vPlain.Valid)
	assert.False(t, vPlain.Encrypted)
	assert.Contains(t, vPlain.Files, "domus.db")
	assert.Contains(t, vPlain.Files, "backup_manifest.json")

	// 2. Encrypted archive with passphrase
	resEnc, err := svc.Create(backup.CreateOptions{
		DBPath:     dbPath,
		ConfigPath: cfgPath,
		OutputDir:  outDir,
		Passphrase: "my-secure-vault-passphrase",
	})
	require.NoError(t, err)

	vEnc, err := svc.VerifyArchive(resEnc.FilePath, "my-secure-vault-passphrase")
	require.NoError(t, err)
	assert.True(t, vEnc.Valid)
	assert.True(t, vEnc.Encrypted)
	assert.Contains(t, vEnc.Files, "domus.db")

	// 3. Encrypted archive with wrong passphrase should fail
	_, errWrong := svc.VerifyArchive(resEnc.FilePath, "wrong-passphrase")
	require.Error(t, errWrong)
}

func makeRealSQLiteDB(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "domus.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);
		INSERT INTO items (name) VALUES ('lamp_living_room'), ('climate_master');
	`)
	require.NoError(t, err)
	return dbPath
}


func TestCreateBackup_IncludesCommittedWALData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "domus-wal.db")
	db, err := sql.Open("sqlite", dbPath+"?_journal_mode=WAL&_busy_timeout=5000")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)

	_, err = db.Exec("PRAGMA wal_autocheckpoint = 0")
	require.NoError(t, err)
	_, err = db.Exec("CREATE TABLE wal_records (id INTEGER PRIMARY KEY, value TEXT NOT NULL)")
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO wal_records(value) VALUES ('committed-in-wal')")
	require.NoError(t, err)

	walInfo, err := os.Stat(dbPath + "-wal")
	require.NoError(t, err, "WAL should remain present while the source connection is open")
	require.Greater(t, walInfo.Size(), int64(32), "committed pages should be present in WAL")

	outDir := t.TempDir()
	svc := backup.NewService()
	result, err := svc.Create(backup.CreateOptions{DBPath: dbPath, OutputDir: outDir})
	require.NoError(t, err)

	restoreDir := t.TempDir()
	require.NoError(t, svc.Restore(backup.RestoreOptions{
		ArchivePath: result.FilePath,
		OutputDir:   restoreDir,
	}))
	restored, err := sql.Open("sqlite", filepath.Join(restoreDir, "domus.db"))
	require.NoError(t, err)
	defer restored.Close()

	var value string
	require.NoError(t, restored.QueryRow("SELECT value FROM wal_records WHERE id = 1").Scan(&value))
	assert.Equal(t, "committed-in-wal", value)
}

func TestRestoreIntegrityCheck_ValidDatabase(t *testing.T) {
	ctx := context.Background()
	dbPath := makeRealSQLiteDB(t)
	outDir := t.TempDir()
	svc := backup.NewService()

	// 1. Create encrypted backup archive with SQLite database
	res, err := svc.Create(backup.CreateOptions{
		DBPath:     dbPath,
		OutputDir:  outDir,
		Passphrase: "vault-passphrase-2026",
	})
	require.NoError(t, err)

	// 2. Validate integrity via SQLite PRAGMA integrity_check sandbox execution
	err = svc.TestRestoreIntegrity(ctx, res.FilePath, "vault-passphrase-2026")
	require.NoError(t, err)

	// 3. Wrong passphrase fails extraction
	errWrong := svc.TestRestoreIntegrity(ctx, res.FilePath, "bad-passphrase")
	require.Error(t, errWrong)
}

