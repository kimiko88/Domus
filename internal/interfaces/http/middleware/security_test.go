// Package middleware — TDD RED: security headers middleware tests.
package middleware_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/stretchr/testify/assert"
)

func nextOK(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func TestSecurityHeaders_SetsExpectedHeaders(t *testing.T) {
	handler := domusmw.SecurityHeaders()(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)

	// Content-Security-Policy
	csp := rr.Header().Get("Content-Security-Policy")
	assert.NotEmpty(t, csp, "CSP header must be set")
	assert.Contains(t, csp, "default-src")
	assert.Contains(t, csp, "img-src 'self' data: blob:")
	assert.Contains(t, csp, "worker-src 'self' blob:")

	// X-Frame-Options
	assert.Equal(t, "DENY", rr.Header().Get("X-Frame-Options"))

	// X-Content-Type-Options
	assert.Equal(t, "nosniff", rr.Header().Get("X-Content-Type-Options"))

	// Referrer-Policy
	assert.NotEmpty(t, rr.Header().Get("Referrer-Policy"))

	// Permissions-Policy
	assert.NotEmpty(t, rr.Header().Get("Permissions-Policy"))
}

func TestCORS_AllowsConfiguredOrigin(t *testing.T) {
	origins := []string{"http://localhost:5173"}
	handler := domusmw.CORS(origins)(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, "http://localhost:5173", rr.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "true", rr.Header().Get("Access-Control-Allow-Credentials"))
}

func TestCORS_RejectsUnknownOrigin(t *testing.T) {
	origins := []string{"http://localhost:5173"}
	handler := domusmw.CORS(origins)(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "http://evil.example.com")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"))
}

func TestCORS_PreflightOptions(t *testing.T) {
	origins := []string{"http://localhost:5173"}
	handler := domusmw.CORS(origins)(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/entities", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "Content-Type, X-CSRF-Token")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusNoContent, rr.Code)
	assert.NotEmpty(t, rr.Header().Get("Access-Control-Allow-Methods"))
	assert.Contains(t, rr.Header().Get("Access-Control-Allow-Headers"), "X-CSRF-Token")
}


func readRequestBody(w http.ResponseWriter, r *http.Request) {
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func TestMaxBodySize_AllowsHomeDocumentUploadWithinDocumentLimit(t *testing.T) {
	handler := domusmw.MaxBodySize(4 << 20)(http.HandlerFunc(readRequestBody))
	body := bytes.NewReader(make([]byte, 12<<20))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/home-care/documents", body)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code, "the route-specific allowance must cover a 12 MiB document and multipart framing")
}

func TestMaxBodySize_AllowsHomeDocumentReplacementWithinDocumentLimit(t *testing.T) {
	handler := domusmw.MaxBodySize(4 << 20)(http.HandlerFunc(readRequestBody))
	body := bytes.NewReader(make([]byte, 12<<20))
	req := httptest.NewRequest(http.MethodPut, "/api/v1/home-care/documents/manual-1", body)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code, "replacement must allow a 12 MiB file and multipart framing")
}

func TestMaxBodySize_RejectsHomeDocumentReplacementAboveRouteLimit(t *testing.T) {
	handler := domusmw.MaxBodySize(4 << 20)(http.HandlerFunc(readRequestBody))
	body := bytes.NewReader(make([]byte, (13<<20)+1))
	req := httptest.NewRequest(http.MethodPut, "/api/v1/home-care/documents/manual-1", body)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code)
}

func TestMaxBodySize_StillEnforcesGlobalLimitForOtherRoutes(t *testing.T) {
	handler := domusmw.MaxBodySize(4 << 20)(http.HandlerFunc(readRequestBody))
	body := bytes.NewReader(make([]byte, (4<<20)+1))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/home-care/assets", body)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code)
}

func TestMaxBodySize_RejectsHomeDocumentRequestAboveRouteLimit(t *testing.T) {
	handler := domusmw.MaxBodySize(4 << 20)(http.HandlerFunc(readRequestBody))
	body := bytes.NewReader(make([]byte, (13<<20)+1))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/home-care/documents", body)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code)
}
