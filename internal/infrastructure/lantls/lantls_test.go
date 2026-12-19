package lantls

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreate_GeneratesPersistsAndFingerprints(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "tls", "lan.crt")
	keyFile := filepath.Join(dir, "tls", "lan.key")
	_, fp1, err := LoadOrCreate(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(fp1) != 64 {
		t.Fatalf("fingerprint len=%d", len(fp1))
	}
	info, err := os.Stat(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key perm %o", info.Mode().Perm())
	}
	_, fp2, err := LoadOrCreate(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if fp1 != fp2 {
		t.Fatal("fingerprint must be stable across restarts")
	}
	// Half a pair fails closed.
	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadOrCreate(certFile, keyFile); err == nil {
		t.Fatal("expected error when only cert exists")
	}
}
