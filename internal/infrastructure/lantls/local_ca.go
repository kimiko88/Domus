// Package lantls provisions a browser-trustable private CA for the optional LAN
// HTTPS listener. The CA private key never leaves the hub; only the public root
// certificate is exposed for deliberate installation on household devices.
package lantls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	DefaultCAFile = "data/tls/lan-ca.crt"
	DefaultCAKeyFile = "data/tls/lan-ca.key"
	certificateRenewBefore = 30 * 24 * time.Hour
)

// LoadOrCreateTrusted uses a stable local root CA when the operator has not
// supplied certificate paths. This makes the LAN HTTPS endpoint usable by
// browsers after the user deliberately installs the public root certificate.
// Custom certificate paths retain the previous operator-managed behavior.
func LoadOrCreateTrusted(certFile, keyFile string) (tls.Certificate, string, string, error) {
	if certFile != "" || keyFile != "" {
		if certFile == "" || keyFile == "" {
			return tls.Certificate{}, "", "", errors.New("lantls: both custom certificate and key paths are required")
		}
		cert, fingerprint, err := LoadOrCreate(certFile, keyFile)
		return cert, fingerprint, "", err
	}
	return loadOrCreateManaged()
}

func loadOrCreateManaged() (tls.Certificate, string, string, error) {
	if err := os.MkdirAll(filepath.Dir(DefaultCAFile), 0o700); err != nil {
		return tls.Certificate{}, "", "", fmt.Errorf("lantls: create CA directory: %w", err)
	}

	caExists, err := pathExists(DefaultCAFile)
	if err != nil { return tls.Certificate{}, "", "", err }
	caKeyExists, err := pathExists(DefaultCAKeyFile)
	if err != nil { return tls.Certificate{}, "", "", err }
	if caExists != caKeyExists {
		return tls.Certificate{}, "", "", fmt.Errorf("lantls: only one of %s / %s exists; refusing to replace the local CA", DefaultCAFile, DefaultCAKeyFile)
	}
	if !caExists {
		if err := generateLocalCA(); err != nil { return tls.Certificate{}, "", "", err }
	}

	caPair, err := tls.LoadX509KeyPair(DefaultCAFile, DefaultCAKeyFile)
	if err != nil { return tls.Certificate{}, "", "", fmt.Errorf("lantls: load local CA key pair: %w", err) }
	caCert, err := x509.ParseCertificate(caPair.Certificate[0])
	if err != nil { return tls.Certificate{}, "", "", fmt.Errorf("lantls: parse local CA: %w", err) }
	caKey, ok := caPair.PrivateKey.(*ecdsa.PrivateKey)
	if !ok { return tls.Certificate{}, "", "", errors.New("lantls: local CA private key is not ECDSA") }
	caPublicKey, ok := caCert.PublicKey.(*ecdsa.PublicKey)
	if !ok || caPublicKey.X.Cmp(caKey.X) != 0 || caPublicKey.Y.Cmp(caKey.Y) != 0 {
		return tls.Certificate{}, "", "", errors.New("lantls: local CA certificate and private key do not match")
	}
	if !caCert.IsCA || !caCert.BasicConstraintsValid || caCert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return tls.Certificate{}, "", "", errors.New("lantls: configured local CA is not valid for signing certificates")
	}
	if time.Until(caCert.NotAfter) <= certificateRenewBefore {
		return tls.Certificate{}, "", "", errors.New("lantls: local CA is expired or near expiry; rotate it deliberately and reinstall the new root certificate on client devices")
	}

	certExists, err := pathExists(DefaultCertFile)
	if err != nil { return tls.Certificate{}, "", "", err }
	keyExists, err := pathExists(DefaultKeyFile)
	if err != nil { return tls.Certificate{}, "", "", err }
	if certExists != keyExists {
		return tls.Certificate{}, "", "", fmt.Errorf("lantls: only one of %s / %s exists; refusing to overwrite", DefaultCertFile, DefaultKeyFile)
	}

	dnsNames, ips := currentLANNamesAndIPs()
	if certExists {
		current, loadErr := tls.LoadX509KeyPair(DefaultCertFile, DefaultKeyFile)
		if loadErr != nil { return tls.Certificate{}, "", "", fmt.Errorf("lantls: load existing LAN certificate: %w", loadErr) }
		leaf, parseErr := x509.ParseCertificate(current.Certificate[0])
		if parseErr != nil { return tls.Certificate{}, "", "", fmt.Errorf("lantls: parse existing LAN certificate: %w", parseErr) }
		if leaf.CheckSignatureFrom(caCert) == nil {
			if certificateCoversCurrentLAN(leaf, dnsNames, ips) {
				current.Leaf = leaf
				return current, Fingerprint(leaf), Fingerprint(caCert), nil
			}
		} else if !(leaf.Subject.CommonName == "domus-lan" && leaf.Issuer.String() == leaf.Subject.String()) {
			return tls.Certificate{}, "", "", errors.New("lantls: existing default LAN certificate is not signed by the Domus local CA; refusing to replace an operator-managed certificate")
		}
		// A legacy Domus self-signed leaf or a leaf missing a newly assigned LAN
		// address is reissued by the stable local CA. Native clients using TOFU
		// leaf pinning must confirm the new leaf fingerprint once.
	}

	cert, fingerprint, err := generateManagedLeaf(caCert, caKey, dnsNames, ips)
	if err != nil { return tls.Certificate{}, "", "", err }
	return cert, fingerprint, Fingerprint(caCert), nil
}

func pathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil { return true, nil }
	if errors.Is(err, os.ErrNotExist) { return false, nil }
	return false, fmt.Errorf("lantls: inspect %s: %w", path, err)
}

func generateLocalCA() error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil { return fmt.Errorf("lantls: generate local CA key: %w", err) }
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil { return fmt.Errorf("lantls: generate local CA serial: %w", err) }
	now := time.Now()
	publicKeyDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil { return fmt.Errorf("lantls: encode local CA public key: %w", err) }
	subjectKeyID := sha256.Sum256(publicKeyDER)
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{CommonName: "Domus LAN Root CA", Organization: []string{"Domus Local Network"}},
		NotBefore: now.Add(-time.Hour),
		NotAfter: now.AddDate(10, 0, 0),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA: true,
		MaxPathLen: 0,
		MaxPathLenZero: true,
		SubjectKeyId: subjectKeyID[:20],
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil { return fmt.Errorf("lantls: create local CA certificate: %w", err) }
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil { return fmt.Errorf("lantls: encode local CA private key: %w", err) }
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := writeAtomic(DefaultCAKeyFile, keyPEM, 0o600); err != nil {
		return fmt.Errorf("lantls: persist local CA private key: %w", err)
	}
	if err := writeAtomic(DefaultCAFile, certPEM, 0o644); err != nil {
		_ = os.Remove(DefaultCAKeyFile)
		return fmt.Errorf("lantls: persist local CA certificate: %w", err)
	}
	return nil
}

func currentLANNamesAndIPs() ([]string, []net.IP) {
	dnsSet := map[string]struct{}{"localhost": {}, "domus.local": {}}
	if hostname, err := os.Hostname(); err == nil && hostname != "" {
		dnsSet[hostname] = struct{}{}
		dnsSet[hostname+".local"] = struct{}{}
	}
	dnsNames := make([]string, 0, len(dnsSet))
	for name := range dnsSet { dnsNames = append(dnsNames, name) }
	sort.Strings(dnsNames)

	ipSet := map[string]net.IP{}
	addIP := func(ip net.IP) {
		if ip == nil || !(ip.IsPrivate() || ip.IsLoopback()) { return }
		if v4 := ip.To4(); v4 != nil { ipSet[v4.String()] = v4; return }
		if normalized := ip.To16(); normalized != nil { ipSet[normalized.String()] = normalized }
	}
	addIP(net.ParseIP("127.0.0.1"))
	addIP(net.ParseIP("::1"))
	if addresses, err := net.InterfaceAddrs(); err == nil {
		for _, address := range addresses {
			switch value := address.(type) {
			case *net.IPNet: addIP(value.IP)
			case *net.IPAddr: addIP(value.IP)
			}
		}
	}
	ipNames := make([]string, 0, len(ipSet))
	for address := range ipSet { ipNames = append(ipNames, address) }
	sort.Strings(ipNames)
	ips := make([]net.IP, 0, len(ipNames))
	for _, address := range ipNames { ips = append(ips, net.ParseIP(address)) }
	return dnsNames, ips
}

func certificateCoversCurrentLAN(cert *x509.Certificate, dnsNames []string, ips []net.IP) bool {
	if time.Until(cert.NotAfter) <= certificateRenewBefore || time.Until(cert.NotBefore) > 0 { return false }
	for _, name := range dnsNames {
		found := false
		for _, existing := range cert.DNSNames { if existing == name { found = true; break } }
		if !found { return false }
	}
	for _, address := range ips {
		found := false
		for _, existing := range cert.IPAddresses { if existing.Equal(address) { found = true; break } }
		if !found { return false }
	}
	return true
}

func generateManagedLeaf(caCert *x509.Certificate, caKey *ecdsa.PrivateKey, dnsNames []string, ips []net.IP) (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil { return tls.Certificate{}, "", fmt.Errorf("lantls: generate LAN server key: %w", err) }
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil { return tls.Certificate{}, "", fmt.Errorf("lantls: generate LAN server serial: %w", err) }
	now := time.Now()
	notAfter := now.Add(825 * 24 * time.Hour)
	if limit := caCert.NotAfter.Add(-24 * time.Hour); limit.Before(notAfter) { notAfter = limit }
	publicKeyDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil { return tls.Certificate{}, "", fmt.Errorf("lantls: encode LAN server public key: %w", err) }
	subjectKeyID := sha256.Sum256(publicKeyDER)
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{CommonName: "domus-lan", Organization: []string{"Domus"}},
		NotBefore: now.Add(-time.Hour),
		NotAfter: notAfter,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: dnsNames,
		IPAddresses: ips,
		AuthorityKeyId: caCert.SubjectKeyId,
		SubjectKeyId: subjectKeyID[:20],
	}
	der, err := x509.CreateCertificate(rand.Reader, template, caCert, &key.PublicKey, caKey)
	if err != nil { return tls.Certificate{}, "", fmt.Errorf("lantls: issue LAN server certificate: %w", err) }
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil { return tls.Certificate{}, "", fmt.Errorf("lantls: encode LAN server private key: %w", err) }
	if err := os.MkdirAll(filepath.Dir(DefaultCertFile), 0o700); err != nil {
		return tls.Certificate{}, "", fmt.Errorf("lantls: create LAN certificate directory: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := writeAtomic(DefaultKeyFile, keyPEM, 0o600); err != nil {
		return tls.Certificate{}, "", fmt.Errorf("lantls: persist LAN server private key: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := writeAtomic(DefaultCertFile, certPEM, 0o644); err != nil {
		_ = os.Remove(DefaultKeyFile)
		return tls.Certificate{}, "", fmt.Errorf("lantls: persist LAN server certificate: %w", err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil { return tls.Certificate{}, "", fmt.Errorf("lantls: load newly issued LAN certificate: %w", err) }
	leaf, err := x509.ParseCertificate(der)
	if err != nil { return tls.Certificate{}, "", err }
	cert.Leaf = leaf
	return cert, Fingerprint(leaf), nil
}

// LocalCAPath returns the public root certificate path used by the generated
// LAN TLS listener. It never returns the private key path.
func LocalCAPath() string { return DefaultCAFile }

// ParseLocalCAPEM validates and returns the DER bytes of the generated public
// root certificate. Callers must never expose DefaultCAKeyFile.
func ParseLocalCAPEM(data []byte) (*x509.Certificate, []byte, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, nil, errors.New("lantls: invalid local CA PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil { return nil, nil, err }
	if !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return nil, nil, errors.New("lantls: downloaded trust certificate is not a valid CA")
	}
	return cert, block.Bytes, nil
}
