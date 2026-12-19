// Package auth provides authentication application logic.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/audit"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/google/uuid"
)

var (
	ErrSetupAlreadyCompleted = errors.New("auth: initial setup has already been completed")
	ErrInvalidCredentials    = errors.New("auth: invalid username or password")
	// ErrSetupForbidden is returned when first-boot setup is attempted without
	// the one-time setup token (or, when no token is configured, from a
	// non-loopback peer). SEC-01: fail closed instead of first-come-admin.
	ErrSetupForbidden = errors.New("auth: setup requires a valid one-time setup token")
	ErrInvalidPin     = errors.New("auth: PIN must be 6-12 digits and not trivially guessable")
	ErrPinTaken       = errors.New("auth: PIN is already in use")
	ErrPinLocked      = errors.New("auth: PIN login temporarily locked after repeated failures")
)

// MaxSessionTTL caps any configured session lifetime (SEC-02). Sessions also
// have an absolute lifetime of the same bound from creation: sliding renewal
// can never extend a session past CreatedAt+MaxSessionTTL.
const MaxSessionTTL = 30 * 24 * time.Hour

// KioskSessionTTL bounds PIN/kiosk sessions regardless of the account TTL.
const KioskSessionTTL = 12 * time.Hour

const (
	minPasswordLength = 12
	maxPasswordLength = 128
	minSetupTokenLen  = 32
)

// ValidatePasswordPolicy enforces the account password policy (SEC-01):
// 12-128 characters, not equal to the username, not a trivial denylist entry.
func ValidatePasswordPolicy(username, password string) error {
	if len(password) < minPasswordLength || len(password) > maxPasswordLength {
		return user.ErrInvalidPassword
	}
	if strings.EqualFold(password, strings.TrimSpace(username)) {
		return user.ErrInvalidPassword
	}
	switch strings.ToLower(password) {
	case "password1234", "password123!", "changeme1234", "domus1234567", "admin1234567", "123456789012":
		return user.ErrInvalidPassword
	}
	return nil
}

// Service coordinates authentication, session lifecycle, and audit logs.
type Service struct {
	userRepo    user.UserRepository
	sessionRepo user.SessionRepository
	inviteRepo  user.InviteRepository
	auditRepo   audit.Repository
	hasher      *crypto.Argon2Hasher
	sessionTTL  time.Duration

	// SEC-01: setupMu serialises first-admin creation in-process; the SQLite
	// repository additionally provides a transactional guard (CreateFirstUser).
	setupMu            sync.Mutex
	setupTokenHash     [sha256.Size]byte
	setupTokenSet      bool
	setupTokenConsumed bool

	// SEC-04: in-memory PIN failure lockout keyed by client IP. The HTTP layer
	// additionally records failures in the persistent banned-IP repository.
	pinMu       sync.Mutex
	pinFailures map[string]*pinFailureState
}

type pinFailureState struct {
	count       int
	lockedUntil time.Time
	lastFailure time.Time
}

// NewService constructs an AuthService.
func NewService(
	userRepo user.UserRepository,
	sessionRepo user.SessionRepository,
	auditRepo audit.Repository,
	hasher *crypto.Argon2Hasher,
	sessionTTL time.Duration,
) *Service {
	if sessionTTL <= 0 {
		sessionTTL = 7 * 24 * time.Hour
	}
	if sessionTTL > MaxSessionTTL {
		sessionTTL = MaxSessionTTL
	}
	s := &Service{
		userRepo:    userRepo,
		sessionRepo: sessionRepo,
		auditRepo:   auditRepo,
		hasher:      hasher,
		sessionTTL:  sessionTTL,
		pinFailures: make(map[string]*pinFailureState),
	}
	// SEC-01: one-time setup token from the environment (installer/first-boot
	// provisioning). Only its SHA-256 is retained.
	if token := strings.TrimSpace(os.Getenv("DOMUS_SETUP_TOKEN")); token != "" {
		s.WithSetupToken(token)
	}
	return s
}

// WithSetupToken configures the one-time first-boot setup token. Tokens
// shorter than 32 characters are rejected and leave setup fail-closed
// (loopback-only) rather than weakly protected.
func (s *Service) WithSetupToken(token string) *Service {
	token = strings.TrimSpace(token)
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if len(token) < minSetupTokenLen {
		s.setupTokenSet = false
		return s
	}
	s.setupTokenHash = sha256.Sum256([]byte(token))
	s.setupTokenSet = true
	s.setupTokenConsumed = false
	return s
}

// SetupTokenConfigured reports whether a valid setup token is configured.
func (s *Service) SetupTokenConfigured() bool {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.setupTokenSet && !s.setupTokenConsumed
}

// WithInvites configures the invite repository on the service.
func (s *Service) WithInvites(inviteRepo user.InviteRepository) *Service {
	s.inviteRepo = inviteRepo
	return s
}

// IsSetupRequired returns true if no users exist in the system yet.
func (s *Service) IsSetupRequired(ctx context.Context) (bool, error) {
	count, err := s.userRepo.Count(ctx)
	if err != nil {
		return false, fmt.Errorf("auth service: check user count: %w", err)
	}
	return count == 0, nil
}

// SetupInitialAdmin provisions the first administrator user during onboarding.
//
// SEC-01: setup is fail-closed. When a one-time setup token is configured
// (DOMUS_SETUP_TOKEN, >=32 chars) the caller must present it via
// SetupCredentials; it is consumed on success. When no token is configured,
// setup is accepted only from a loopback peer, so a freshly booted appliance
// exposed on the LAN cannot be claimed by the first remote caller. Callers
// that pass no credentials (internal/tests) are treated as local provisioning.
// Creation is serialised in-process and, with the SQLite repository, guarded
// by a BEGIN IMMEDIATE transaction so concurrent requests cannot both win.
func (s *Service) SetupInitialAdmin(ctx context.Context, username, password string, creds ...SetupCredentials) (*user.User, error) {
	trimmedUser := strings.TrimSpace(username)
	if len(trimmedUser) < 3 || len(trimmedUser) > 64 {
		return nil, user.ErrInvalidUsername
	}
	if err := ValidatePasswordPolicy(trimmedUser, password); err != nil {
		return nil, err
	}

	s.setupMu.Lock()
	defer s.setupMu.Unlock()

	if len(creds) > 0 {
		if err := s.authorizeSetupLocked(creds[0]); err != nil {
			return nil, err
		}
	}

	required, err := s.IsSetupRequired(ctx)
	if err != nil {
		return nil, err
	}
	if !required {
		return nil, ErrSetupAlreadyCompleted
	}

	hash, err := s.hasher.HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("auth service: failed to hash password: %w", err)
	}

	now := time.Now().UTC()
	admin := &user.User{
		ID:           uuid.NewString(),
		Username:     trimmedUser,
		PasswordHash: hash,
		Role:         user.RoleAdmin,
		Enabled:      true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if guard, ok := s.userRepo.(interface {
		CreateFirstUser(context.Context, *user.User) (bool, error)
	}); ok {
		created, err := guard.CreateFirstUser(ctx, admin)
		if err != nil {
			return nil, fmt.Errorf("auth service: failed to create admin: %w", err)
		}
		if !created {
			return nil, ErrSetupAlreadyCompleted
		}
	} else if err := s.userRepo.Create(ctx, admin); err != nil {
		return nil, fmt.Errorf("auth service: failed to create admin: %w", err)
	}

	// One-time token: consumed only after the admin exists.
	s.setupTokenConsumed = true

	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorSystem,
		Action:     "auth.setup.admin_created",
		TargetType: "user",
		TargetID:   admin.ID,
		Payload:    fmt.Sprintf(`{"username":%q}`, admin.Username),
		CreatedAt:  now,
	}); err != nil {
		return nil, fmt.Errorf("auth: audit setup: %w", err)
	}

	return admin, nil
}

// SetupCredentials carries the proof presented to the setup endpoint.
type SetupCredentials struct {
	Token    string
	RemoteIP string
}

func (s *Service) authorizeSetupLocked(creds SetupCredentials) error {
	if s.setupTokenSet {
		if s.setupTokenConsumed {
			return ErrSetupForbidden
		}
		candidate := sha256.Sum256([]byte(strings.TrimSpace(creds.Token)))
		if subtle.ConstantTimeCompare(candidate[:], s.setupTokenHash[:]) != 1 {
			return ErrSetupForbidden
		}
		return nil
	}
	// No token configured: loopback only.
	ip := net.ParseIP(strings.TrimSpace(creds.RemoteIP))
	if ip == nil || !ip.IsLoopback() {
		return ErrSetupForbidden
	}
	return nil
}

// Login authenticates credentials, establishes a session, and writes audit records.
func (s *Service) Login(ctx context.Context, username, password, ip, userAgent string) (*user.Session, *user.User, error) {
	u, err := s.userRepo.GetByUsername(ctx, strings.TrimSpace(username))
	if err != nil {
		// Dummy verify to mitigate timing attacks against non-existent users
		_, _ = s.hasher.VerifyPassword("dummy_password", "$argon2id$v=19$m=32768,t=1,p=1$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNo")
		_ = s.recordLoginAudit(ctx, "auth.login.failed", "", username, ip, userAgent, "user not found")
		return nil, nil, ErrInvalidCredentials
	}

	if !u.Enabled {
		_ = s.recordLoginAudit(ctx, "auth.login.failed", u.ID, username, ip, userAgent, "user disabled")
		return nil, nil, user.ErrUserDisabled
	}

	match, err := s.hasher.VerifyPassword(password, u.PasswordHash)
	if err != nil || !match {
		_ = s.recordLoginAudit(ctx, "auth.login.failed", u.ID, username, ip, userAgent, "password mismatch")
		return nil, nil, ErrInvalidCredentials
	}

	// Create random session token
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, nil, fmt.Errorf("auth service: failed to generate session token: %w", err)
	}
	sessionID := hex.EncodeToString(tokenBytes)

	now := time.Now().UTC()
	sess := &user.Session{
		ID:        sessionID,
		UserID:    u.ID,
		ExpiresAt: now.Add(s.sessionTTL),
		CreatedAt: now,
		IPAddress: ip,
		UserAgent: userAgent,
	}

	if err := s.sessionRepo.Create(ctx, sess); err != nil {
		return nil, nil, fmt.Errorf("auth service: failed to persist session: %w", err)
	}

	_ = s.recordLoginAudit(ctx, "auth.login.success", u.ID, username, ip, userAgent, "")
	return sess, u, nil
}

// VerifyPassword re-checks a user's current password for sensitive actions.
func (s *Service) VerifyPassword(ctx context.Context, userID, password string) (bool, error) {
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("auth service: load user for re-authentication: %w", err)
	}
	if !u.Enabled || password == "" {
		return false, nil
	}
	return s.hasher.VerifyPassword(password, u.PasswordHash)
}

// Logout terminates an active session and records the action.
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	sess, err := s.sessionRepo.GetByID(ctx, sessionID)
	if err != nil {
		return nil // idempotent logout
	}

	if err := s.sessionRepo.Delete(ctx, sessionID); err != nil {
		return fmt.Errorf("auth service: failed to delete session: %w", err)
	}

	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorLocalUser,
		ActorID:    sess.UserID,
		Action:     "auth.logout",
		TargetType: "session",
		TargetID:   sessionID,
		CreatedAt:  time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("auth: audit critical operation: %w", err)
	}

	return nil
}

// ValidateSession verifies if a session exists, is not expired, and user is active.
func (s *Service) ValidateSession(ctx context.Context, sessionID string) (*user.User, *user.Session, error) {
	if sessionID == "" {
		return nil, nil, user.ErrSessionNotFound
	}

	sess, err := s.sessionRepo.GetByID(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now().UTC()
	// SEC-02: absolute session lifetime. Even a session whose stored expiry
	// was extended (legacy 90-day sliding) dies at CreatedAt+MaxSessionTTL.
	absoluteExpiry := sess.CreatedAt.Add(MaxSessionTTL)
	if !sess.CreatedAt.IsZero() && !absoluteExpiry.After(now) {
		_ = s.sessionRepo.Delete(ctx, sessionID)
		return nil, nil, user.ErrSessionExpired
	}
	if !sess.ExpiresAt.After(now) {
		_ = s.sessionRepo.Delete(ctx, sessionID)
		return nil, nil, user.ErrSessionExpired
	}
	if !sess.CreatedAt.IsZero() && sess.ExpiresAt.After(absoluteExpiry) {
		sess.ExpiresAt = absoluteExpiry
	}

	u, err := s.userRepo.GetByID(ctx, sess.UserID)
	if err != nil {
		return nil, nil, err
	}

	if !u.Enabled {
		return nil, nil, user.ErrUserDisabled
	}

	if u.IsGuestExpired() {
		_ = s.sessionRepo.Delete(ctx, sessionID)
		return nil, nil, user.ErrGuestExpired
	}
	// Sliding idle expiration. Long-lived sessions are extended at most once
	// per 24 hours; shorter TTLs use half their configured lifetime as the threshold.
	renewAfter := s.sessionTTL - 24*time.Hour
	if renewAfter <= 0 {
		renewAfter = s.sessionTTL / 2
	}
	if sess.ExpiresAt.Sub(now) <= renewAfter {
		if updater, ok := s.sessionRepo.(interface {
			UpdateExpiration(context.Context, string, time.Time) error
		}); ok {
			newExpiry := now.Add(s.sessionTTL)
			if !sess.CreatedAt.IsZero() && newExpiry.After(absoluteExpiry) {
				newExpiry = absoluteExpiry
			}
			if err := updater.UpdateExpiration(ctx, sessionID, newExpiry); err != nil {
				return nil, nil, fmt.Errorf("auth service: renew session expiry: %w", err)
			}
			sess.ExpiresAt = newExpiry
		}
	}
	return u, sess, nil
}

// validatePin enforces SEC-04 PIN policy: 6-12 digits, no repeated-digit or
// simple sequential PINs.
func validatePin(pin string) error {
	if len(pin) < 6 || len(pin) > 12 {
		return ErrInvalidPin
	}
	allSame, ascending, descending := true, true, true
	for i := 0; i < len(pin); i++ {
		if pin[i] < '0' || pin[i] > '9' {
			return ErrInvalidPin
		}
		if i > 0 {
			if pin[i] != pin[0] {
				allSame = false
			}
			if pin[i] != pin[i-1]+1 {
				ascending = false
			}
			if pin[i] != pin[i-1]-1 {
				descending = false
			}
		}
	}
	if allSame || ascending || descending {
		return ErrInvalidPin
	}
	return nil
}

const (
	pinMaxFailures   = 5
	pinLockDuration  = 15 * time.Minute
	pinFailureWindow = 15 * time.Minute
	maxTrackedPinIPs = 10000
)

func (s *Service) pinLocked(ip string) bool {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	st, ok := s.pinFailures[ip]
	return ok && time.Now().Before(st.lockedUntil)
}

func (s *Service) recordPinFailure(ip string) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	now := time.Now()
	st, ok := s.pinFailures[ip]
	if !ok {
		if len(s.pinFailures) >= maxTrackedPinIPs {
			for k, v := range s.pinFailures {
				if now.Sub(v.lastFailure) > pinFailureWindow && now.After(v.lockedUntil) {
					delete(s.pinFailures, k)
				}
			}
			if len(s.pinFailures) >= maxTrackedPinIPs {
				return
			}
		}
		st = &pinFailureState{}
		s.pinFailures[ip] = st
	}
	if now.Sub(st.lastFailure) > pinFailureWindow {
		st.count = 0
	}
	st.count++
	st.lastFailure = now
	if st.count >= pinMaxFailures {
		st.lockedUntil = now.Add(pinLockDuration)
		st.count = 0
	}
}

func (s *Service) clearPinFailures(ip string) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	delete(s.pinFailures, ip)
}

// findUserByPin verifies the presented PIN against Argon2id hashes at rest
// (SEC-04). Legacy plaintext PINs are never accepted: they must be recreated.
func (s *Service) findUserByPin(ctx context.Context, pin string) (*user.User, error) {
	users, err := s.userRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	var match *user.User
	for _, u := range users {
		if u.PinCode == "" || !strings.HasPrefix(u.PinCode, "$argon2id$") {
			continue
		}
		ok, verr := s.hasher.VerifyPassword(pin, u.PinCode)
		if verr == nil && ok {
			if match != nil {
				// Duplicate PINs must never resolve arbitrarily.
				return nil, ErrInvalidCredentials
			}
			match = u
		}
	}
	if match == nil {
		return nil, ErrInvalidCredentials
	}
	return match, nil
}

// LoginWithPin authenticates a guest quickly with a PIN for wall-mounted
// tablet kiosks. SEC-04: PINs are Argon2id-hashed, failures lock the source
// IP, sessions are short-lived, and privileged (admin/operator) accounts can
// never authenticate by PIN, so PIN login cannot bypass 2FA on them.
func (s *Service) LoginWithPin(ctx context.Context, pin, ip, userAgent string) (*user.Session, *user.User, error) {
	cleanPin := strings.TrimSpace(pin)
	if cleanPin == "" {
		return nil, nil, ErrInvalidCredentials
	}
	if s.pinLocked(ip) {
		_ = s.recordLoginAudit(ctx, "auth.kiosk_login.failed", "", "kiosk_pin", ip, userAgent, "PIN login locked")
		return nil, nil, ErrPinLocked
	}

	u, err := s.findUserByPin(ctx, cleanPin)
	if err != nil {
		s.recordPinFailure(ip)
		_ = s.recordLoginAudit(ctx, "auth.kiosk_login.failed", "", "kiosk_pin", ip, userAgent, "invalid PIN")
		return nil, nil, ErrInvalidCredentials
	}

	if u.Role == user.RoleAdmin || u.Role == user.RoleOperator {
		s.recordPinFailure(ip)
		_ = s.recordLoginAudit(ctx, "auth.kiosk_login.failed", u.ID, u.Username, ip, userAgent, "privileged account PIN login refused")
		return nil, nil, ErrInvalidCredentials
	}
	if !u.Enabled {
		_ = s.recordLoginAudit(ctx, "auth.kiosk_login.failed", u.ID, u.Username, ip, userAgent, "user disabled")
		return nil, nil, user.ErrUserDisabled
	}
	if u.IsGuestExpired() {
		_ = s.recordLoginAudit(ctx, "auth.kiosk_login.failed", u.ID, u.Username, ip, userAgent, "guest expired")
		return nil, nil, user.ErrGuestExpired
	}
	// Guests must carry an expiry (SEC-04); a guest without one is refused.
	if u.IsGuest && u.GuestExpiresAt == nil {
		_ = s.recordLoginAudit(ctx, "auth.kiosk_login.failed", u.ID, u.Username, ip, userAgent, "guest without expiry refused")
		return nil, nil, user.ErrGuestExpired
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, nil, fmt.Errorf("auth service: failed to generate session token: %w", err)
	}
	sessionID := hex.EncodeToString(tokenBytes)

	now := time.Now().UTC()
	expiresAt := now.Add(KioskSessionTTL)
	if u.GuestExpiresAt != nil && u.GuestExpiresAt.Before(expiresAt) {
		expiresAt = *u.GuestExpiresAt
	}
	sess := &user.Session{
		ID:        sessionID,
		UserID:    u.ID,
		ExpiresAt: expiresAt,
		CreatedAt: now,
		IPAddress: ip,
		UserAgent: userAgent,
	}

	if err := s.sessionRepo.Create(ctx, sess); err != nil {
		return nil, nil, fmt.Errorf("auth service: failed to persist session: %w", err)
	}
	s.clearPinFailures(ip)

	_ = s.recordLoginAudit(ctx, "auth.kiosk_login.success", u.ID, u.Username, ip, userAgent, "PIN unlocked")
	return sess, u, nil
}

// KioskLogin is an alias for LoginWithPin to support wall tablets and kiosk PIN authentication.
func (s *Service) KioskLogin(ctx context.Context, pin, ip, userAgent string) (*user.Session, *user.User, error) {
	return s.LoginWithPin(ctx, pin, ip, userAgent)
}

// CreateGuest creates a guest user with a hashed PIN and a mandatory expiry.
// SEC-04: PIN policy, uniqueness across accounts, expiry required and capped
// at 30 days; the returned user never carries the PIN (hash only, json:"-").
func (s *Service) CreateGuest(ctx context.Context, username, pin string, validHours int, kioskMode bool) (*user.User, error) {
	trimmedUser := strings.TrimSpace(username)
	if len(trimmedUser) < 3 || len(trimmedUser) > 64 {
		return nil, user.ErrInvalidUsername
	}
	cleanPin := strings.TrimSpace(pin)
	if err := validatePin(cleanPin); err != nil {
		return nil, err
	}
	if validHours <= 0 {
		return nil, fmt.Errorf("auth: guest expiry (valid_hours) is required")
	}
	if validHours > 30*24 {
		return nil, fmt.Errorf("auth: guest expiry must not exceed 30 days")
	}

	// Uniqueness: verify against every existing PIN hash.
	if existing, err := s.findUserByPin(ctx, cleanPin); err == nil && existing != nil {
		return nil, ErrPinTaken
	} else if err != nil && !errors.Is(err, ErrInvalidCredentials) {
		return nil, err
	}

	now := time.Now().UTC()
	exp := now.Add(time.Duration(validHours) * time.Hour)

	pinHash, err := s.hasher.HashPassword(cleanPin)
	if err != nil {
		return nil, fmt.Errorf("auth: hash PIN: %w", err)
	}
	dummyHash, err := s.hasher.HashPassword("guest_" + uuid.NewString())
	if err != nil {
		return nil, fmt.Errorf("auth: hash guest credential: %w", err)
	}

	u := &user.User{
		ID:             uuid.NewString(),
		Username:       trimmedUser,
		PasswordHash:   dummyHash,
		Role:           user.RoleGuest,
		Enabled:        true,
		IsGuest:        true,
		GuestExpiresAt: &exp,
		PinCode:        pinHash,
		KioskMode:      kioskMode,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if err := s.userRepo.Create(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Service) recordLoginAudit(ctx context.Context, action, userID, username, ip, ua, reason string) error {
	payload := fmt.Sprintf(`{"username":%q,"ip":%q,"user_agent":%q`, username, ip, ua)
	if reason != "" {
		payload += fmt.Sprintf(`,"reason":%q}`, reason)
	} else {
		payload += "}"
	}

	actorType := audit.ActorLocalUser
	if userID == "" {
		actorType = audit.ActorSystem
	}

	return s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  actorType,
		ActorID:    userID,
		Action:     action,
		TargetType: "auth",
		Payload:    payload,
		CreatedAt:  time.Now().UTC(),
	})
}
