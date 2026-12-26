package lantls

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func withWorkingDirectory(t *testing.T, dir string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil { t.Fatal(err) }
	if err := os.Chdir(dir); err != nil { t.Fatal(err) }
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil { t.Errorf("restore working directory: %v", err) }
	})
}

func TestLoadOrCreateTrustedPersistsCAAndIssuesLANCertificate(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)

	cert, leafFingerprint, caFingerprint, err := LoadOrCreateTrusted("", "")
	if err != nil { t.Fatal(err) }
	if len(leafFingerprint) != 64 || len(caFingerprint) != 64 {
		t.Fatalf("unexpected fingerprints: leaf=%d CA=%d", len(leafFingerprint), len(caFingerprint))
	}
	if cert.Leaf == nil { t.Fatal("server certificate leaf was not parsed") }

	caPEM, err := os.ReadFile(DefaultCAFile)
	if err != nil { t.Fatal(err) }
	ca, _, err := ParseLocalCAPEM(caPEM)
	if err != nil { t.Fatal(err) }
	if cert.Leaf.CheckSignatureFrom(ca) != nil { t.Fatal("LAN server certificate is not signed by the local CA") }

	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := cert.Leaf.Verify(x509.VerifyOptions{
		Roots: roots,
		DNSName: "domus.local",
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil { t.Fatalf("server certificate does not verify for domus.local: %v", err) }

	for _, path := range []string{DefaultCAKeyFile, DefaultKeyFile} {
		info, err := os.Stat(path)
		if err != nil { t.Fatal(err) }
		if info.Mode().Perm() != 0o600 { t.Fatalf("%s permissions=%o; want 0600", path, info.Mode().Perm()) }
	}

	_, leafAgain, caAgain, err := LoadOrCreateTrusted("", "")
	if err != nil { t.Fatal(err) }
	if leafAgain != leafFingerprint || caAgain != caFingerprint {
		t.Fatal("CA and leaf fingerprints must remain stable across restarts")
	}
}

func TestLoadOrCreateTrustedMigratesLegacyDomusLeaf(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)

	_, oldFingerprint, err := LoadOrCreate(DefaultCertFile, DefaultKeyFile)
	if err != nil { t.Fatal(err) }
	_, newFingerprint, caFingerprint, err := LoadOrCreateTrusted("", "")
	if err != nil { t.Fatal(err) }
	if newFingerprint == oldFingerprint { t.Fatal("migration should issue a CA-signed leaf certificate") }
	if len(caFingerprint) != 64 { t.Fatalf("CA fingerprint length=%d", len(caFingerprint)) }

	caPEM, err := os.ReadFile(DefaultCAFile)
	if err != nil { t.Fatal(err) }
	caBlock, _ := pem.Decode(caPEM)
	if caBlock == nil { t.Fatal("local CA certificate PEM is missing") }
	ca, err := x509.ParseCertificate(caBlock.Bytes)
	if err != nil { t.Fatal(err) }
	serverPair, err := tls.LoadX509KeyPair(DefaultCertFile, DefaultKeyFile)
	if err != nil { t.Fatal(err) }
	leaf, err := x509.ParseCertificate(serverPair.Certificate[0])
	if err != nil { t.Fatal(err) }
	if leaf.CheckSignatureFrom(ca) != nil { t.Fatal("migrated server certificate is not signed by local CA") }
}

func TestLoadOrCreateTrustedRejectsPartialCAKeyPair(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.MkdirAll(filepath.Dir(DefaultCAFile), 0o700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(DefaultCAFile, []byte("operator-owned certificate"), 0o644); err != nil { t.Fatal(err) }
	if _, _, _, err := LoadOrCreateTrusted("", ""); err == nil {
		t.Fatal("expected a partial local CA key pair to fail closed")
	}
}
