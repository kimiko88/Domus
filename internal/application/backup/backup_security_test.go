package backup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/domus-hub/domus/internal/application/backup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// C12: master.key travels with the (encrypted) backup and is restored,
// otherwise DB envelope secrets are unrecoverable on a new machine.
func TestBackup_IncludesAndRestoresMasterKey(t *testing.T) {
	dbPath := makeTempDB(t)
	key := bytes.Repeat([]byte{0x42}, 32)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(dbPath), "master.key"), key, 0o600))
	svc := backup.NewService()
	res, err := svc.Create(backup.CreateOptions{DBPath: dbPath, OutputDir: t.TempDir(), Passphrase: "vault-passphrase-2026", RequireMasterKey: true})
	require.NoError(t, err)
	assert.True(t, res.IncludesMasterKey)
	v, err := svc.VerifyArchive(res.FilePath, "vault-passphrase-2026")
	require.NoError(t, err)
	assert.True(t, v.IncludesMasterKey)
	restoreDir := t.TempDir()
	require.NoError(t, svc.Restore(backup.RestoreOptions{ArchivePath: res.FilePath, OutputDir: restoreDir, Passphrase: "vault-passphrase-2026"}))
	got, err := os.ReadFile(filepath.Join(restoreDir, "master.key"))
	require.NoError(t, err)
	assert.Equal(t, key, got)
	info, err := os.Stat(filepath.Join(restoreDir, "master.key"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// A plain archive must never silently carry the master key.
func TestBackup_PlainArchiveRefusesMasterKey(t *testing.T) {
	dbPath := makeTempDB(t)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(dbPath), "master.key"), bytes.Repeat([]byte{1}, 32), 0o600))
	_, err := backup.NewService().Create(backup.CreateOptions{DBPath: dbPath, OutputDir: t.TempDir()})
	require.Error(t, err)
	_, err = backup.NewService().Create(backup.CreateOptions{DBPath: dbPath, OutputDir: t.TempDir(), AllowPlaintextMasterKey: true})
	require.NoError(t, err)
}

func writeArchive(t *testing.T, members map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range members {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data))}))
		_, err := tw.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	path := filepath.Join(t.TempDir(), "hostile.tar.gz")
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))
	return path
}

// SEC-17: hostile members / traversal are rejected before touching dest.
func TestRestore_HostileArchiveRejectedDestUntouched(t *testing.T) {
	dest := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dest, "domus.db"), []byte("original"), 0o600))
	for _, members := range []map[string][]byte{
		{"../evil": []byte("x"), "domus.db": []byte("y"), "backup_manifest.json": []byte(`{"version":"1"}`)},
		{"domus.db": []byte("not sqlite"), "backup_manifest.json": []byte(`{"version":"1"}`)},
		{"domus.db": []byte("x")}, // no manifest
	} {
		err := backup.NewService().Restore(backup.RestoreOptions{ArchivePath: writeArchive(t, members), OutputDir: dest})
		require.Error(t, err)
		got, _ := os.ReadFile(filepath.Join(dest, "domus.db"))
		assert.Equal(t, "original", string(got))
	}
}

// Tampering with a member after creation breaks the manifest hash and
// the destination is left untouched.
func TestRestore_TamperedMemberRejected(t *testing.T) {
	dbPath := makeTempDB(t)
	svc := backup.NewService()
	res, err := svc.Create(backup.CreateOptions{DBPath: dbPath, OutputDir: t.TempDir()})
	require.NoError(t, err)
	// Rebuild archive with a different (valid) DB but original manifest.
	otherDB := makeTempDB(t)
	otherBytes, err := os.ReadFile(otherDB)
	require.NoError(t, err)
	manifest := readTarGzFile(t, res.FilePath, "backup_manifest.json")
	archive := writeArchive(t, map[string][]byte{"domus.db": otherBytes, "backup_manifest.json": []byte(manifest)})
	dest := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dest, "domus.db"), []byte("original"), 0o600))
	err = svc.Restore(backup.RestoreOptions{ArchivePath: archive, OutputDir: dest})
	require.Error(t, err)
	got, _ := os.ReadFile(filepath.Join(dest, "domus.db"))
	assert.Equal(t, "original", string(got))
}

// Crash mid-commit: journal + rollback copies restore the old set.
func TestRecoverInterruptedRestore_RollsBack(t *testing.T) {
	dest := t.TempDir()
	rollback := filepath.Join(dest, ".domus-restore-rollback-test")
	require.NoError(t, os.MkdirAll(rollback, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(rollback, "domus.db"), []byte("old-db"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dest, "domus.db"), []byte("half-new-db"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dest, "master.key"), []byte("new-key"), 0o600))
	journal := `{"rollback_dir":".domus-restore-rollback-test","files":["master.key","domus.db"],"existed":{"domus.db":true}}`
	require.NoError(t, os.WriteFile(filepath.Join(dest, ".domus-restore-journal.json"), []byte(journal), 0o600))
	require.NoError(t, backup.RecoverInterruptedRestore(dest))
	got, _ := os.ReadFile(filepath.Join(dest, "domus.db"))
	assert.Equal(t, "old-db", string(got))
	_, err := os.Stat(filepath.Join(dest, "master.key"))
	assert.True(t, os.IsNotExist(err), "file created by interrupted restore must be removed")
	_, err = os.Stat(filepath.Join(dest, ".domus-restore-journal.json"))
	assert.True(t, os.IsNotExist(err))
	// Idempotent no-op afterwards.
	require.NoError(t, backup.RecoverInterruptedRestore(dest))
}
