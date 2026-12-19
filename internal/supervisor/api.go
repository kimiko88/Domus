package supervisor

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type peerConnContextKey struct{}

// APIServer exposes the local Unix domain socket API for the supervisor.
// SEC-05: every endpoint except ping/health requires authentication, either
// a >=32 character bearer token (DOMUS_SUPERVISOR_TOKEN, header
// X-Domus-Supervisor-Token or Authorization: Bearer) or Unix peer credentials
// for root/the domus user. With neither, management endpoints fail closed.
type APIServer struct {
	engine    *Engine
	mux       *http.ServeMux
	tokenHash [sha256.Size]byte
	hasToken  bool
}

// NewAPIServer creates and registers all supervisor management endpoints.
func NewAPIServer(engine *Engine) *APIServer {
	s := &APIServer{
		engine: engine,
		mux:    http.NewServeMux(),
	}
	if token := strings.TrimSpace(os.Getenv("DOMUS_SUPERVISOR_TOKEN")); len(token) >= 32 {
		s.tokenHash = sha256.Sum256([]byte(token))
		s.hasToken = true
	}
	s.registerRoutes()
	return s
}

// WithToken configures the supervisor API token explicitly (tests/wiring).
func (s *APIServer) WithToken(token string) *APIServer {
	if len(strings.TrimSpace(token)) >= 32 {
		s.tokenHash = sha256.Sum256([]byte(strings.TrimSpace(token)))
		s.hasToken = true
	}
	return s
}

// Handler returns the authenticated HTTP handler for testing and serving.
func (s *APIServer) Handler() http.Handler {
	return s.authenticate(s.mux)
}

func (s *APIServer) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/supervisor/ping" || r.URL.Path == "/api/v1/supervisor/health" {
			next.ServeHTTP(w, r)
			return
		}
		if conn, ok := r.Context().Value(peerConnContextKey{}).(net.Conn); ok && peerAuthorized(conn) {
			next.ServeHTTP(w, r)
			return
		}
		if s.hasToken {
			candidate := strings.TrimSpace(r.Header.Get("X-Domus-Supervisor-Token"))
			if candidate == "" {
				if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
					candidate = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
				}
			}
			if candidate != "" {
				sum := sha256.Sum256([]byte(candidate))
				if subtle.ConstantTimeCompare(sum[:], s.tokenHash[:]) == 1 {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "supervisor authentication required"})
	})
}

func (s *APIServer) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/supervisor/ping", s.handlePing)
	s.mux.HandleFunc("GET /api/v1/supervisor/status", s.handleStatus)
	s.mux.HandleFunc("GET /api/v1/supervisor/health", s.handleHealth)
	s.mux.HandleFunc("POST /api/v1/supervisor/core/restart", s.handleCoreRestart)
	s.mux.HandleFunc("POST /api/v1/supervisor/update/confirm", s.handleUpdateConfirm)
	s.mux.HandleFunc("POST /api/v1/supervisor/update/rollback", s.handleUpdateRollback)

	// App Management Endpoints
	s.mux.HandleFunc("GET /api/v1/apps", s.handleListApps)
	s.mux.HandleFunc("GET /api/v1/apps/{id}", s.handleGetApp)
	s.mux.HandleFunc("POST /api/v1/apps/install", s.handleInstallApp)
	s.mux.HandleFunc("POST /api/v1/apps/{id}/start", s.handleStartApp)
	s.mux.HandleFunc("POST /api/v1/apps/{id}/stop", s.handleStopApp)
	s.mux.HandleFunc("DELETE /api/v1/apps/{id}", s.handleUninstallApp)

	// System Diagnostics & Maintenance Endpoints
	s.mux.HandleFunc("GET /api/v1/system/diagnostics", s.handleDiagnostics)
	s.mux.HandleFunc("GET /api/v1/system/diagnostics/export", s.handleDiagnosticsExport)
	s.mux.HandleFunc("GET /api/v1/system/maintenance/status", s.handleMaintenanceStatus)
	s.mux.HandleFunc("POST /api/v1/system/maintenance/enable", s.handleMaintenanceEnable)
	s.mux.HandleFunc("POST /api/v1/system/maintenance/disable", s.handleMaintenanceDisable)
}

func (s *APIServer) handlePing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status": "pong",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *APIServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	st := s.engine.GetStatus()
	writeJSON(w, http.StatusOK, st)
}

func (s *APIServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	st := s.engine.GetStatus()
	if st.CoreHealthy {
		writeJSON(w, http.StatusOK, map[string]string{"status": "healthy"})
	} else {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unhealthy"})
	}
}

func (s *APIServer) handleCoreRestart(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.RestartCore(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "core restart initiated"})
}

func (s *APIServer) handleUpdateConfirm(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.rauc.MarkGood(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "slot confirmed good"})
}

func (s *APIServer) handleUpdateRollback(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.rauc.Rollback(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "rollback initiated"})
}

func (s *APIServer) handleListApps(w http.ResponseWriter, r *http.Request) {
	apps, err := s.engine.GetAppManager().ListApps(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, apps)
}

func (s *APIServer) handleGetApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	manifest, status, err := s.engine.GetAppManager().GetApp(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"manifest": manifest,
		"status":   status,
	})
}

func (s *APIServer) handleInstallApp(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil || len(body) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request body with manifest is required"})
		return
	}
	manifest, err := s.engine.GetAppManager().Install(r.Context(), body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, manifest)
}

func (s *APIServer) handleStartApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.engine.GetAppManager().Start(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "app started"})
}

func (s *APIServer) handleStopApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.engine.GetAppManager().Stop(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "app stopped"})
}

func (s *APIServer) handleUninstallApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	purge := r.URL.Query().Get("purge") == "true"
	if err := s.engine.GetAppManager().Uninstall(r.Context(), id, purge); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "app uninstalled"})
}

func (s *APIServer) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	diag, err := s.engine.GetDiagnosticsCollector().Collect(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, diag)
}

func (s *APIServer) handleDiagnosticsExport(w http.ResponseWriter, r *http.Request) {
	export, err := s.engine.GetDiagnosticsCollector().Export(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, export)
}

func (s *APIServer) handleMaintenanceStatus(w http.ResponseWriter, r *http.Request) {
	status := s.engine.GetMaintenanceManager().GetStatus()
	writeJSON(w, http.StatusOK, status)
}

func (s *APIServer) handleMaintenanceEnable(w http.ResponseWriter, r *http.Request) {
	var req EnableMaintenanceRequest
	if r.Body != nil && r.ContentLength > 0 {
		_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	}
	status, err := s.engine.GetMaintenanceManager().Enable(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *APIServer) handleMaintenanceDisable(w http.ResponseWriter, r *http.Request) {
	status, err := s.engine.GetMaintenanceManager().Disable(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// ServeUnix binds the HTTP server to a Unix Domain Socket with proper permissions.
func (s *APIServer) ServeUnix(ctx context.Context, socketPath string) error {
	if err := os.MkdirAll(filepath.Dir(socketPath), 0750); err != nil {
		return err
	}
	_ = os.Chmod(filepath.Dir(socketPath), 0750)
	_ = os.Remove(socketPath)

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return err
	}
	defer listener.Close()
	defer os.Remove(socketPath)

	_ = os.Chmod(socketPath, 0660)

	server := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			return context.WithValue(ctx, peerConnContextKey{}, conn)
		},
	}

	go func() {
		<-ctx.Done()
		_ = server.Shutdown(context.Background())
	}()

	return server.Serve(listener)
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
