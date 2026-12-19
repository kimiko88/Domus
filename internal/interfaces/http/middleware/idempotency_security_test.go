package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/interfaces/http/middleware"
)

// SEC-03: same key under a different user, path or body must not replay;
// auth endpoints and Set-Cookie responses are never cached.
func TestIdempotencyScoping(t *testing.T) {
	store := middleware.NewIdempotencyStore(time.Minute)
	defer store.Close()
	calls := 0
	handler := middleware.Idempotency(store)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.Contains(r.URL.Path, "/auth/") || r.URL.Query().Get("cookie") == "1" {
			http.SetCookie(w, &http.Cookie{Name: "domus_session", Value: "secret"})
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	}))

	do := func(userID, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("X-Idempotency-Key", "shared-key")
		if userID != "" {
			req = req.WithContext(middleware.WithUser(req.Context(), &user.User{ID: userID}))
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	do("user-a", "/api/v1/things", `{"x":1}`)
	do("user-a", "/api/v1/things", `{"x":1}`) // replay
	if calls != 1 {
		t.Fatalf("same user/path/body should replay, calls=%d", calls)
	}
	do("user-b", "/api/v1/things", `{"x":1}`) // cross-user: execute
	do("user-a", "/api/v1/other", `{"x":1}`)  // cross-path: execute
	do("user-a", "/api/v1/things", `{"x":2}`) // cross-body: execute
	if calls != 4 {
		t.Fatalf("scoped keys must execute independently, calls=%d", calls)
	}

	do("user-a", "/api/v1/auth/login", `{"x":1}`)
	do("user-a", "/api/v1/auth/login", `{"x":1}`)
	if calls != 6 {
		t.Fatalf("auth responses must never be cached, calls=%d", calls)
	}

	rec := do("user-a", "/api/v1/things?cookie=1", `{"x":1}`)
	if len(rec.Result().Cookies()) == 0 {
		t.Fatal("first response should carry its cookie")
	}
	callsBefore := calls
	rec = do("user-a", "/api/v1/things?cookie=1", `{"x":1}`)
	if calls != callsBefore+1 {
		t.Fatal("Set-Cookie responses must not be replayed from cache")
	}
	_ = rec

	// Oversized key rejected.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/things", strings.NewReader("{}"))
	req.Header.Set("X-Idempotency-Key", strings.Repeat("k", 200))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized key: got %d", rec.Code)
	}
}
