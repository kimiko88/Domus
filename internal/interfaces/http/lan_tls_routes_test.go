package http_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/lantls"
	serverpkg "github.com/domus-hub/domus/internal/interfaces/http"
)

func TestLANTrustRoutesExposeOnlyPublicCAArtifacts(t *testing.T) {
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	_, _, caFingerprint, err := lantls.LoadOrCreateTrusted("", "")
	if err != nil {
		t.Fatal(err)
	}
	srv := serverpkg.NewServer(config.ServerConfig{
		Host: "127.0.0.1",
		Port: 8080,
		CookieSecure: true,
		LAN: config.LANServerConfig{
			Enabled: true,
			Host: "127.0.0.1",
			Port: 8081,
		},
	}, "test", time.Now(), nil)

	caResponse := httptest.NewRecorder()
	srv.Router().ServeHTTP(caResponse, httptest.NewRequest(http.MethodGet, "/.well-known/domus/lan-ca.crt", nil))
	if caResponse.Code != http.StatusOK {
		t.Fatalf("CA download status=%d body=%s", caResponse.Code, caResponse.Body.String())
	}
	if got := caResponse.Header().Get("X-Domus-CA-SHA256"); got != caFingerprint {
		t.Fatalf("CA fingerprint header=%q, want %q", got, caFingerprint)
	}
	if !strings.Contains(caResponse.Body.String(), "BEGIN CERTIFICATE") {
		t.Fatal("CA route did not return a PEM certificate")
	}
	if strings.Contains(caResponse.Body.String(), "PRIVATE KEY") {
		t.Fatal("CA route must never expose private key material")
	}

	profileResponse := httptest.NewRecorder()
	srv.Router().ServeHTTP(profileResponse, httptest.NewRequest(http.MethodGet, "/.well-known/domus/lan-ca.mobileconfig", nil))
	if profileResponse.Code != http.StatusOK {
		t.Fatalf("Apple profile status=%d body=%s", profileResponse.Code, profileResponse.Body.String())
	}
	if !strings.Contains(profileResponse.Body.String(), "com.apple.security.root") {
		t.Fatal("Apple profile does not contain a root certificate payload")
	}
	if got := profileResponse.Header().Get("X-Domus-CA-SHA256"); got != caFingerprint {
		t.Fatalf("Apple profile fingerprint header=%q, want %q", got, caFingerprint)
	}
}
