package auth_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/domus-hub/domus/internal/application/auth"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SEC-01: with a setup token configured, remote setup without it is refused,
// the correct token works exactly once.
func TestSetupTokenRequiredAndConsumed(t *testing.T) {
	svc, _ := setupAuthService(t)
	ctx := context.Background()
	svc.WithSetupToken("setup-token-0123456789abcdef0123456789")

	_, err := svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42",
		auth.SetupCredentials{Token: "wrong", RemoteIP: "192.168.1.50"})
	assert.ErrorIs(t, err, auth.ErrSetupForbidden)

	_, err = svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42",
		auth.SetupCredentials{RemoteIP: "127.0.0.1"})
	assert.ErrorIs(t, err, auth.ErrSetupForbidden, "loopback does not bypass a configured token")

	admin, err := svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42",
		auth.SetupCredentials{Token: "setup-token-0123456789abcdef0123456789", RemoteIP: "192.168.1.50"})
	require.NoError(t, err)
	assert.Equal(t, user.RoleAdmin, admin.Role)
	assert.False(t, svc.SetupTokenConfigured(), "token consumed")
}

// SEC-01: without a token, setup is loopback-only.
func TestSetupLoopbackOnlyWithoutToken(t *testing.T) {
	svc, _ := setupAuthService(t)
	ctx := context.Background()
	_, err := svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42",
		auth.SetupCredentials{RemoteIP: "192.168.1.50"})
	assert.ErrorIs(t, err, auth.ErrSetupForbidden)
	_, err = svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42",
		auth.SetupCredentials{RemoteIP: "127.0.0.1"})
	require.NoError(t, err)
}

// SEC-01: concurrent setup creates exactly one admin.
func TestSetupConcurrentSingleAdmin(t *testing.T) {
	svc, repos := setupAuthService(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.SetupInitialAdmin(ctx, "admin"+string(rune('a'+i)), "Str0ng!Passphrase42")
		}(i)
	}
	wg.Wait()
	successes := 0
	for _, err := range errs {
		if err == nil {
			successes++
		}
	}
	assert.Equal(t, 1, successes)
	count, err := repos.Users.Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestPasswordPolicy(t *testing.T) {
	assert.Error(t, auth.ValidatePasswordPolicy("admin", "short"))
	assert.Error(t, auth.ValidatePasswordPolicy("admin", "password1234"))
	assert.Error(t, auth.ValidatePasswordPolicy("longusername1", "longusername1"))
	assert.Error(t, auth.ValidatePasswordPolicy("admin", strings.Repeat("a", 129)))
	assert.NoError(t, auth.ValidatePasswordPolicy("admin", "Str0ng!Passphrase42"))
}

// SEC-04: PIN policy, hashing, uniqueness, mandatory expiry, lockout, JSON.
func TestGuestPinSecurity(t *testing.T) {
	svc, repos := setupAuthService(t)
	ctx := context.Background()
	_, err := svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42")
	require.NoError(t, err)

	_, err = svc.CreateGuest(ctx, "guest-one", "1234", 24, true)
	assert.ErrorIs(t, err, auth.ErrInvalidPin, "short PIN refused")
	_, err = svc.CreateGuest(ctx, "guest-one", "123456", 24, true)
	assert.ErrorIs(t, err, auth.ErrInvalidPin, "sequential PIN refused")
	_, err = svc.CreateGuest(ctx, "guest-one", "739184", 0, true)
	assert.Error(t, err, "expiry is mandatory")

	guest, err := svc.CreateGuest(ctx, "guest-one", "739184", 24, true)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(guest.PinCode, "$argon2id$"), "PIN hashed at rest")
	raw, err := json.Marshal(guest)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "739184")
	assert.NotContains(t, string(raw), "pin")

	_, err = svc.CreateGuest(ctx, "guest-two", "739184", 24, true)
	assert.ErrorIs(t, err, auth.ErrPinTaken, "duplicate PIN refused")

	var storedPin string
	require.NoError(t, repos.DB.QueryRowContext(ctx,
		`SELECT pin_code FROM users WHERE id = ?`, guest.ID).Scan(&storedPin))
	assert.True(t, strings.HasPrefix(storedPin, "$argon2id$"))
	assert.NotContains(t, storedPin, "739184")

	// Lockout after 5 failures from one IP.
	for i := 0; i < 5; i++ {
		_, _, err = svc.LoginWithPin(ctx, "000001", "192.168.1.99", "kiosk")
		assert.Error(t, err)
	}
	_, _, err = svc.LoginWithPin(ctx, "739184", "192.168.1.99", "kiosk")
	assert.ErrorIs(t, err, auth.ErrPinLocked)

	// Correct PIN from another IP still works and session is short-lived.
	sess, _, err := svc.LoginWithPin(ctx, "739184", "192.168.1.100", "kiosk")
	require.NoError(t, err)
	assert.LessOrEqual(t, sess.ExpiresAt.Sub(sess.CreatedAt), auth.KioskSessionTTL)

	// SEC-08: session token hashed at rest.
	var storedID string
	require.NoError(t, repos.DB.QueryRowContext(ctx,
		`SELECT id FROM sessions WHERE user_id = ?`, guest.ID).Scan(&storedID))
	assert.True(t, strings.HasPrefix(storedID, "sha256:"))
	assert.NotEqual(t, sess.ID, storedID)
}

// SEC-09: invite token hashed at rest; concurrent redemption creates one user.
func TestInviteHashAndRace(t *testing.T) {
	svc, repos := setupAuthService(t)
	ctx := context.Background()
	admin, err := svc.SetupInitialAdmin(ctx, "admin", "Str0ng!Passphrase42")
	require.NoError(t, err)
	svc.WithInvites(repos.Invites)

	invite, err := svc.CreateFamilyInvite(ctx, admin.ID, user.RoleOperator, 0)
	require.NoError(t, err)
	require.NotEmpty(t, invite.Token)

	var storedToken string
	require.NoError(t, repos.DB.QueryRowContext(ctx,
		`SELECT token FROM family_invites WHERE id = ?`, invite.ID).Scan(&storedToken))
	assert.True(t, strings.HasPrefix(storedToken, "sha256:"))
	assert.NotEqual(t, invite.Token, storedToken)

	listed, err := svc.ListFamilyInvites(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Empty(t, listed[0].Token, "list never returns tokens")

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, errs[i] = svc.RegisterWithInvite(ctx, invite.Token,
				"racer"+string(rune('a'+i)), "Str0ng!Passphrase42", "", "192.168.1.10", "test")
		}(i)
	}
	wg.Wait()
	successes := 0
	for _, err := range errs {
		if err == nil {
			successes++
		}
	}
	assert.Equal(t, 1, successes, "exactly one racer gets an account")
	count, err := repos.Users.Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count, "admin + single invited user, no orphan accounts")
}
