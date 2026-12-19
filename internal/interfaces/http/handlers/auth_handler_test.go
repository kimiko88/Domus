// Package handlers_test tests the AuthHandler HTTP endpoints (TDD red-to-green phase).
package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/auth"
	domauth "github.com/domus-hub/domus/internal/domain/auth"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/domus-hub/domus/internal/interfaces/http/handlers"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupAuthHandler(t *testing.T) (*handlers.AuthHandler, *auth.Service, *sqlite.Repositories) {
	t.Helper()
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "auth_handler_test.db")

	db, err := sqlite.Open(config.DatabaseConfig{
		Path:          dbPath,
		WALMode:       true,
		BusyTimeoutMs: 5000,
		MaxOpenConns:  1,
	})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	require.NoError(t, sqlite.Migrate(ctx, db))

	t.Cleanup(func() {
		_ = db.Close()
	})

	repos := sqlite.NewRepositories(db)
	cipher, _ := crypto.NewEnvelopeCipher(make([]byte, 32))
	repos.WithCipher(cipher)
	hasher := crypto.NewArgon2Hasher(crypto.Argon2Params{
		Memory:      32 * 1024,
		Iterations:  1,
		Parallelism: 1,
		SaltLength:  16,
		KeyLength:   32,
	})

	svc := auth.NewService(repos.Users, repos.Sessions, repos.Audit, hasher, 24*time.Hour)
	handler := handlers.NewAuthHandler(svc, false)
	return handler, svc, repos
}

func TestAuthHandler_Setup(t *testing.T) {
	handler, _, _ := setupAuthHandler(t)

	// 1. Initial setup succeeds
	body := map[string]string{
		"username": "admin",
		"password": "Str0ng!Passphrase42",
	}
	jsonBody, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewReader(jsonBody))
	req.RemoteAddr = "127.0.0.1:1234" // SEC-01: loopback-only without setup token
	rr := httptest.NewRecorder()

	handler.Setup(rr, req)

	assert.Equal(t, http.StatusCreated, rr.Code)

	var resp map[string]any
	err := json.Unmarshal(rr.Body.Bytes(), &resp)
	require.NoError(t, err)
	assert.Equal(t, "admin", resp["username"])
	assert.Equal(t, "admin", resp["role"])

	// 2. Second setup returns 409 Conflict
	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewReader(jsonBody))
	req2.RemoteAddr = "127.0.0.1:1234"
	handler.Setup(rr2, req2)

	assert.Equal(t, http.StatusConflict, rr2.Code)
}

func TestAuthHandler_LoginAndLogout(t *testing.T) {
	handler, svc, _ := setupAuthHandler(t)
	ctx := context.Background()

	// Provision admin
	_, err := svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42")
	require.NoError(t, err)

	// 1. Login with invalid password -> 401
	badLoginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "WrongPassword!",
	})
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(badLoginBody))
	rrBad := httptest.NewRecorder()
	handler.Login(rrBad, reqBad)

	assert.Equal(t, http.StatusUnauthorized, rrBad.Code)

	// 2. Login with correct password -> 200 + Set-Cookie
	goodLoginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "Str0ng!Passphrase42",
	})
	reqGood := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(goodLoginBody))
	rrGood := httptest.NewRecorder()
	handler.Login(rrGood, reqGood)

	assert.Equal(t, http.StatusOK, rrGood.Code)

	// Check cookie
	cookies := rrGood.Result().Cookies()
	var sessionCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == domusmw.SessionCookieName {
			sessionCookie = c
			break
		}
	}
	require.NotNil(t, sessionCookie, "domus_session cookie must be set")
	assert.True(t, sessionCookie.HttpOnly)
	assert.NotEmpty(t, sessionCookie.Value)

	// 3. Logout clears cookie -> 204
	reqLogout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	reqLogout.AddCookie(sessionCookie)
	reqLogout = reqLogout.WithContext(domusmw.WithSession(reqLogout.Context(), &user.Session{ID: sessionCookie.Value}))
	rrLogout := httptest.NewRecorder()

	handler.Logout(rrLogout, reqLogout)
	assert.Equal(t, http.StatusNoContent, rrLogout.Code)

	logoutCookies := rrLogout.Result().Cookies()
	var clearedCookie *http.Cookie
	for _, c := range logoutCookies {
		if c.Name == domusmw.SessionCookieName {
			clearedCookie = c
			break
		}
	}
	require.NotNil(t, clearedCookie)
	assert.Equal(t, -1, clearedCookie.MaxAge)
}

func TestVerifyAndEnable2FARequiresPasscodeJSON(t *testing.T) {
	handler, svc, repos := setupAuthHandler(t)
	ctx := context.Background()
	admin, err := svc.SetupInitialAdmin(ctx, "verify_2fa_admin", "Str0ng!Passphrase42")
	require.NoError(t, err)

	secret, err := auth.GenerateTOTPSecret()
	require.NoError(t, err)
	require.NoError(t, repos.TwoFactor.Save(ctx, &domauth.TwoFactorConfig{
		UserID:      admin.ID,
		Secret:      secret,
		IsEnabled:   false,
		BackupCodes: []string{"ABCD-EFGH"},
	}))
	handler.WithSecurity(repos.TwoFactor, nil)

	call := func(payload map[string]string) *httptest.ResponseRecorder {
		body, marshalErr := json.Marshal(payload)
		require.NoError(t, marshalErr)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/2fa/verify-and-enable", bytes.NewReader(body))
		req = req.WithContext(domusmw.WithUser(req.Context(), admin))
		rr := httptest.NewRecorder()
		handler.VerifyAndEnable2FA(rr, req)
		return rr
	}

	// The former frontend field name ("code") must not enable the account.
	require.Equal(t, http.StatusBadRequest, call(map[string]string{
		"code": auth.GenerateTOTPPasscode(secret, time.Now().UTC()),
	}).Code)
	cfg, err := repos.TwoFactor.Get(ctx, admin.ID)
	require.NoError(t, err)
	require.False(t, cfg.IsEnabled)

	// The API contract is "passcode", as declared by VerifyAndEnable2FA.
	response := call(map[string]string{
		"passcode": auth.GenerateTOTPPasscode(secret, time.Now().UTC()),
	})
	require.Equal(t, http.StatusOK, response.Code)
	cfg, err = repos.TwoFactor.Get(ctx, admin.ID)
	require.NoError(t, err)
	require.True(t, cfg.IsEnabled)
}

func TestDisable2FARequiresPasswordAndCurrentSecondFactor(t *testing.T) {
	handler, svc, repos := setupAuthHandler(t)
	ctx := context.Background()
	admin, err := svc.SetupInitialAdmin(ctx, "secure_admin", "Str0ng!Passphrase42")
	require.NoError(t, err)

	secret, err := auth.GenerateTOTPSecret()
	require.NoError(t, err)
	require.NoError(t, repos.TwoFactor.Save(ctx, &domauth.TwoFactorConfig{
		UserID: admin.ID, Secret: secret, IsEnabled: true,
		BackupCodes: []string{"ABCD-EFGH"},
	}))
	handler.WithSecurity(repos.TwoFactor, nil)

	call := func(password, code string) *httptest.ResponseRecorder {
		body, marshalErr := json.Marshal(map[string]string{"password": password, "two_factor_code": code})
		require.NoError(t, marshalErr)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/2fa/disable", bytes.NewReader(body))
		req = req.WithContext(domusmw.WithUser(req.Context(), admin))
		rr := httptest.NewRecorder()
		handler.Disable2FA(rr, req)
		return rr
	}

	require.Equal(t, http.StatusUnauthorized, call("WrongPassword!", auth.GenerateTOTPPasscode(secret, time.Now().UTC())).Code)
	require.Equal(t, http.StatusUnauthorized, call("Str0ng!Passphrase42", "").Code)
	cfg, err := repos.TwoFactor.Get(ctx, admin.ID)
	require.NoError(t, err)
	require.True(t, cfg.IsEnabled, "failed re-authentication must not disable 2FA")

	code := auth.GenerateTOTPPasscode(secret, time.Now().UTC())
	require.Equal(t, http.StatusOK, call("Str0ng!Passphrase42", code).Code)
	_, err = repos.TwoFactor.Get(ctx, admin.ID)
	require.ErrorIs(t, err, domauth.ErrTwoFactorNotFound)
}

func TestSetup2FADoesNotReplaceEnabledConfiguration(t *testing.T) {
	handler, svc, repos := setupAuthHandler(t)
	ctx := context.Background()
	admin, err := svc.SetupInitialAdmin(ctx, "two_factor_admin", "Str0ng!Passphrase42")
	require.NoError(t, err)
	original := &domauth.TwoFactorConfig{
		UserID: admin.ID, Secret: "JBSWY3DPEHPK3PXP", IsEnabled: true,
		BackupCodes: []string{"ABCD-EFGH"},
	}
	require.NoError(t, repos.TwoFactor.Save(ctx, original))
	handler.WithSecurity(repos.TwoFactor, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/2fa/setup", bytes.NewReader([]byte(`{"password":"Str0ng!Passphrase42"}`)))
	req = req.WithContext(domusmw.WithUser(req.Context(), admin))
	rr := httptest.NewRecorder()
	handler.Setup2FA(rr, req)

	require.Equal(t, http.StatusConflict, rr.Code)
	persisted, err := repos.TwoFactor.Get(ctx, admin.ID)
	require.NoError(t, err)
	require.True(t, persisted.IsEnabled)
	require.Equal(t, original.Secret, persisted.Secret)
	require.Equal(t, original.BackupCodes, persisted.BackupCodes)
}

// SEC-08 integration: browsers (no X-Domus-Auth-Mode) get the session only
// via the HttpOnly cookie; native clients explicitly opting in with
// "X-Domus-Auth-Mode: bearer" also receive the token in JSON.
func TestAuthHandler_LoginAndKioskBearerOnlyOnExplicitNativeRequest(t *testing.T) {
	handler, svc, _ := setupAuthHandler(t)
	ctx := context.Background()
	_, err := svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42")
	require.NoError(t, err)
	_, err = svc.CreateGuest(ctx, "kioskguest", "739184", 24, true)
	require.NoError(t, err)

	login := func(authMode string) (map[string]any, *http.Cookie) {
		body, _ := json.Marshal(map[string]string{"username": "admin", "password": "Str0ng!Passphrase42"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		if authMode != "" {
			req.Header.Set(handlers.AuthModeHeader, authMode)
		}
		rr := httptest.NewRecorder()
		handler.Login(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		var cookie *http.Cookie
		for _, c := range rr.Result().Cookies() {
			if c.Name == domusmw.SessionCookieName {
				cookie = c
			}
		}
		require.NotNil(t, cookie)
		require.True(t, cookie.HttpOnly)
		return resp, cookie
	}

	// Browser: no token in JSON, cookie only.
	resp, _ := login("")
	_, hasToken := resp["token"]
	assert.False(t, hasToken, "browser login must not echo the session token in JSON")

	// Unknown mode: still cookie-only.
	resp, _ = login("cookie")
	_, hasToken = resp["token"]
	assert.False(t, hasToken)

	// Native client: token in JSON, identical to the cookie session.
	resp, cookie := login("bearer")
	assert.Equal(t, cookie.Value, resp["token"])

	// Case-insensitive opt-in.
	resp, cookie = login("Bearer")
	assert.Equal(t, cookie.Value, resp["token"])

	kiosk := func(authMode string) map[string]any {
		body, _ := json.Marshal(map[string]string{"pin": "739184"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/kiosk-login", bytes.NewReader(body))
		req.RemoteAddr = "192.168.1.50:1234"
		if authMode != "" {
			req.Header.Set(handlers.AuthModeHeader, authMode)
		}
		rr := httptest.NewRecorder()
		handler.KioskLogin(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		return resp
	}

	resp = kiosk("")
	_, hasToken = resp["token"]
	assert.False(t, hasToken, "browser kiosk login must not echo the session token in JSON")
	resp = kiosk("bearer")
	assert.NotEmpty(t, resp["token"])
}
