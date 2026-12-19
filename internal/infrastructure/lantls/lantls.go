// Package lantls provisions the LAN HTTPS certificate. When the operator
// opts into the LAN TLS listener without supplying cert/key paths, a
// persistent self-signed EC certificate is generated once (key 0600) and
// reused, so enabling TLS is a one-flag opt-in and the fingerprint the
// mobile apps pin stays stable across restarts.
package lantls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Default paths used when LAN TLS is enabled without explicit files.
const (
	DefaultCertFile = "data/tls/lan.crt"
	DefaultKeyFile  = "data/tls/lan.key"
)

// LoadOrCreate loads the key pair, generating and persisting a
// self-signed certificate first when both files are absent. If exactly
// one file exists it fails closed instead of overwriting operator data.
// An expired (or <30 days left) generated/existing cert is regenerated
// only when it is self-signed for this hub (issuer == subject and CN
// domus-lan); operator-provided certs are never silently replaced.
func LoadOrCreate(certFile, keyFile string) (tls.Certificate, string, error) {
	if certFile == "" {
		certFile = DefaultCertFile
	}
	if keyFile == "" {
		keyFile = DefaultKeyFile
	}
	_, certErr := os.Stat(certFile)
	_, keyErr := os.Stat(keyFile)
	certExists, keyExists := certErr == nil, keyErr == nil
	if certExists != keyExists {
		return tls.Certificate{}, "", fmt.Errorf("lantls: only one of %s / %s exists; refusing to overwrite", certFile, keyFile)
	}
	if certExists {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return tls.Certificate{}, "", fmt.Errorf("lantls: load key pair: %w", err)
		}
		leaf, err := x509.ParseCertificate(cert.Certificate[0])
		if err != nil {
			return tls.Certificate{}, "", err
		}
		ours := leaf.Subject.CommonName == "domus-lan" && leaf.Issuer.String() == leaf.Subject.String()
		if ours && time.Until(leaf.NotAfter) < 30*24*time.Hour {
			if err := generate(certFile, keyFile); err != nil {
				return tls.Certificate{}, "", err
			}
			return LoadOrCreate(certFile, keyFile)
		}
		cert.Leaf = leaf
		return cert, Fingerprint(leaf), nil
	}
	if err := generate(certFile, keyFile); err != nil {
		return tls.Certificate{}, "", err
	}
	return LoadOrCreate(certFile, keyFile)
}

// Fingerprint returns the SHA-256 leaf fingerprint as lowercase hex,
// matching the mDNS TXT fp= value and the mobile pairing display.
func Fingerprint(leaf *x509.Certificate) string {
	sum := sha256.Sum256(leaf.Raw)
	return hex.EncodeToString(sum[:])
}

func generate(certFile, keyFile string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	hostname, _ := os.Hostname()
	dnsNames := []string{"localhost", "domus.local"}
	if hostname != "" {
		dnsNames = append(dnsNames, hostname, hostname+".local")
	}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && (ipnet.IP.IsPrivate() || ipnet.IP.IsLoopback()) {
				ips = append(ips, ipnet.IP)
			}
		}
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "domus-lan", Organization: []string{"Domus"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(825 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(keyFile), 0o700); err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := writeAtomic(keyFile, keyPEM, 0o600); err != nil {
		return err
	}
	return writeAtomic(certFile, certPEM, 0o644)
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".lantls-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
