package supervisor_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/domus-hub/domus/internal/supervisor"
)

// SEC-05: management endpoints require auth; ping stays public.
func TestSupervisorAPIRequiresAuth(t *testing.T) {
	cfg := supervisor.DefaultConfig()
	cfg.DataDir = t.TempDir()
	engine := supervisor.NewEngine(cfg, newMockRuntime(), newMockRauc(), &MockHealthChecker{returnHealthy: true})
	handler := supervisor.NewAPIServer(engine).WithToken("test-supervisor-token-0123456789").Handler()

	for _, path := range []string{
		"/api/v1/supervisor/status",
		"/api/v1/apps",
		"/api/v1/system/diagnostics",
		"/api/v1/system/maintenance/status",
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without token: got %d, want 401", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/system/maintenance/enable", strings.NewReader(`{}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("maintenance enable without token: got %d, want 401", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/ping", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("ping: got %d, want 200", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/status", nil)
	req.Header.Set("X-Domus-Supervisor-Token", "test-supervisor-token-0123456789")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status with token: got %d, want 200", rec.Code)
	}
}

// SEC-05: digest mandatory, host network gated, sensitive mounts refused.
func TestManifestSecurityValidation(t *testing.T) {
	base := `
id: test-app
name: Test
version: "1.0.0"
image: "example/app:1.0"
%s
permissions:
  network: { mode: "%s" }
  storage: [{ path: "%s", volume_name: "data" }]
resources: { memory_limit_mb: 128 }
`
	digest := `image_digest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`

	cases := []struct {
		name     string
		manifest string
		wantErr  string
	}{
		{"missing digest", sprintfManifest(base, "", "bridge", "/data"), "image_digest is required"},
		{"host network", sprintfManifest(base, digest, "host", "/data"), "host is forbidden"},
		{"etc mount", sprintfManifest(base, digest, "bridge", "/etc/cron.d"), "forbidden storage mount path"},
		{"comma mount", sprintfManifest(base, digest, "bridge", "/data,x"), "forbidden storage mount path"},
		{"ok", sprintfManifest(base, digest, "bridge", "/data"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := supervisor.ParseAndValidateManifest([]byte(tc.manifest))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !strings.Contains(m.PinnedImage(), "@sha256:") {
					t.Fatalf("pinned image missing digest: %s", m.PinnedImage())
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func sprintfManifest(format, digest, mode, mount string) string {
	out := format
	for _, v := range []string{digest, mode, mount} {
		out = strings.Replace(out, "%s", v, 1)
	}
	return out
}

// SEC-05: runtime refuses unpinned images and host network by default.
func TestRuntimeRejectsUnpinnedAndHost(t *testing.T) {
	runtime := supervisor.NewContainerdRuntime("/nonexistent/containerd.sock")
	err := runtime.EnsureContainer(context.Background(), "domus-app-x", supervisor.ContainerConfig{
		Image: "example/app:latest",
	})
	if err == nil || !strings.Contains(err.Error(), "digest-pinned") {
		t.Fatalf("unpinned image: %v", err)
	}
	err = runtime.EnsureContainer(context.Background(), "domus-app-x", supervisor.ContainerConfig{
		Image:       "example/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		NetworkMode: "host",
	})
	if err == nil || !strings.Contains(err.Error(), "host networking") {
		t.Fatalf("host network: %v", err)
	}
}
