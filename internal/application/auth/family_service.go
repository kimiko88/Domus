// Package auth provides family member management and invitation lifecycle logic.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/domain/audit"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/google/uuid"
)

var (
	ErrCannotDemoteLastAdmin = errors.New("auth: cannot demote the only remaining administrator")
	ErrCannotRemoveLastAdmin = errors.New("auth: cannot remove the only remaining administrator")
	ErrCannotRemoveSelf      = errors.New("auth: cannot remove own account")
	ErrUsernameTaken         = errors.New("auth: username is already taken")
	ErrInviteRepoNotSet      = errors.New("auth: invite repository not configured")
)

// CreateFamilyInvite generates a new invitation token for a designated role.
func (s *Service) CreateFamilyInvite(ctx context.Context, creatorID string, role user.Role, ttl time.Duration) (*user.FamilyInvite, error) {
	if s.inviteRepo == nil {
		return nil, ErrInviteRepoNotSet
	}
	if !role.Valid() {
		return nil, user.ErrInvalidRole
	}
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour // default 7 days
	}
	// SEC-09: invite lifetime is capped; long-lived bearer links are refused.
	if ttl > 7*24*time.Hour {
		return nil, fmt.Errorf("auth: invite expiry must not exceed 7 days")
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("auth: failed to generate invite token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)

	now := time.Now().UTC()
	invite := &user.FamilyInvite{
		ID:              uuid.NewString(),
		Token:           token,
		Role:            role,
		CreatedByUserID: creatorID,
		ExpiresAt:       now.Add(ttl),
		CreatedAt:       now,
	}

	if err := s.inviteRepo.Create(ctx, invite); err != nil {
		return nil, fmt.Errorf("auth: failed to store invite: %w", err)
	}

	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorLocalUser,
		ActorID:    creatorID,
		Action:     "family.invite_created",
		TargetType: "family_invite",
		TargetID:   invite.ID,
		Payload:    fmt.Sprintf(`{"role":%q,"expires_at":%q}`, string(role), invite.ExpiresAt.Format(time.RFC3339)),
		CreatedAt:  now,
	}); err != nil {
		return nil, fmt.Errorf("auth: audit invite: %w", err)
	}

	return invite, nil
}

// GetInviteByToken retrieves invitation details for verification prior to registration.
func (s *Service) GetInviteByToken(ctx context.Context, token string) (*user.FamilyInvite, error) {
	if s.inviteRepo == nil {
		return nil, ErrInviteRepoNotSet
	}
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return nil, user.ErrInviteNotFound
	}
	return s.inviteRepo.GetByToken(ctx, trimmed)
}

// ListFamilyInvites retrieves all pending active invitations. Tokens are
// hashed at rest (SEC-09) and never returned by list endpoints: the plaintext
// is shown exactly once, at creation.
func (s *Service) ListFamilyInvites(ctx context.Context) ([]*user.FamilyInvite, error) {
	if s.inviteRepo == nil {
		return nil, ErrInviteRepoNotSet
	}
	invites, err := s.inviteRepo.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	for _, inv := range invites {
		inv.Token = ""
	}
	return invites, nil
}

// RevokeFamilyInvite removes an active invitation.
func (s *Service) RevokeFamilyInvite(ctx context.Context, id string) error {
	if s.inviteRepo == nil {
		return ErrInviteRepoNotSet
	}
	if err := s.inviteRepo.Delete(ctx, id); err != nil {
		return fmt.Errorf("auth: failed to delete invite: %w", err)
	}

	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorSystem,
		Action:     "family.invite_revoked",
		TargetType: "family_invite",
		TargetID:   id,
		Payload:    "{}",
		CreatedAt:  time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("auth: audit critical operation: %w", err)
	}

	return nil
}

// RegisterWithInvite registers a new family member account using a valid invitation token.
func (s *Service) RegisterWithInvite(
	ctx context.Context,
	token, username, password, email, ip, userAgent string,
) (*user.User, *user.Session, error) {
	if s.inviteRepo == nil {
		return nil, nil, ErrInviteRepoNotSet
	}

	invite, err := s.inviteRepo.GetByToken(ctx, strings.TrimSpace(token))
	if err != nil {
		return nil, nil, err
	}

	if invite.IsUsed() {
		return nil, nil, user.ErrInviteUsed
	}
	if invite.IsExpired() {
		return nil, nil, user.ErrInviteExpired
	}

	trimmedUser := strings.TrimSpace(username)
	if len(trimmedUser) < 3 || len(trimmedUser) > 64 {
		return nil, nil, user.ErrInvalidUsername
	}
	if err := ValidatePasswordPolicy(trimmedUser, password); err != nil {
		return nil, nil, err
	}

	// Verify username availability
	existing, err := s.userRepo.GetByUsername(ctx, trimmedUser)
	if err == nil && existing != nil {
		return nil, nil, ErrUsernameTaken
	}

	hash, err := s.hasher.HashPassword(password)
	if err != nil {
		return nil, nil, fmt.Errorf("auth: hash password: %w", err)
	}

	now := time.Now().UTC()
	newUser := &user.User{
		ID:           uuid.NewString(),
		Username:     trimmedUser,
		Email:        strings.TrimSpace(email),
		PasswordHash: hash,
		Role:         invite.Role, // Enforce role decided by family creator
		Enabled:      true,
		Permissions:  user.DefaultPermissions("", invite.Role),
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	newUser.Permissions.UserID = newUser.ID
	// SEC-09: consume the invite and create the account atomically. With the
	// SQLite repository both happen in one transaction, so a losing racer
	// never gets an account. The fallback compensates by deleting the user
	// if consumption fails.
	if consumer, ok := s.inviteRepo.(interface {
		ConsumeInviteAndCreateUser(context.Context, string, *user.User, time.Time) error
	}); ok {
		if err := consumer.ConsumeInviteAndCreateUser(ctx, invite.ID, newUser, now); err != nil {
			return nil, nil, err
		}
	} else {
		if err := s.userRepo.Create(ctx, newUser); err != nil {
			return nil, nil, fmt.Errorf("auth: create user: %w", err)
		}
		if err := s.inviteRepo.MarkUsed(ctx, invite.ID, newUser.ID, now); err != nil {
			_ = s.userRepo.Delete(ctx, newUser.ID)
			return nil, nil, fmt.Errorf("auth: consume invite: %w", err)
		}
	}

	// Create active session immediately
	sessionTokenBytes := make([]byte, 32)
	if _, err := rand.Read(sessionTokenBytes); err != nil {
		return nil, nil, fmt.Errorf("auth: generate session: %w", err)
	}
	sessionID := hex.EncodeToString(sessionTokenBytes)

	session := &user.Session{
		ID:        sessionID,
		UserID:    newUser.ID,
		ExpiresAt: now.Add(s.sessionTTL),
		CreatedAt: now,
		IPAddress: ip,
		UserAgent: userAgent,
	}
	if err := s.sessionRepo.Create(ctx, session); err != nil {
		return nil, nil, fmt.Errorf("auth: create session: %w", err)
	}

	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorLocalUser,
		ActorID:    newUser.ID,
		Action:     "family.member_joined",
		TargetType: "user",
		TargetID:   newUser.ID,
		Payload:    fmt.Sprintf(`{"username":%q,"role":%q,"invite_id":%q}`, newUser.Username, string(newUser.Role), invite.ID),
		CreatedAt:  now,
	}); err != nil {
		return nil, nil, fmt.Errorf("auth: audit member joined: %w", err)
	}

	return newUser, session, nil
}

// ListFamilyMembers returns all registered users belonging to the family.
func (s *Service) ListFamilyMembers(ctx context.Context) ([]*user.User, error) {
	return s.userRepo.List(ctx)
}

// UpdateFamilyMemberRole updates a member's authorization role.
func (s *Service) UpdateFamilyMemberRole(ctx context.Context, adminID, targetUserID string, newRole user.Role) error {
	if !newRole.Valid() {
		return user.ErrInvalidRole
	}

	target, err := s.userRepo.GetByID(ctx, targetUserID)
	if err != nil {
		return err
	}

	// If demoting an admin, ensure at least one other admin remains
	if target.Role == user.RoleAdmin && newRole != user.RoleAdmin {
		allUsers, err := s.userRepo.List(ctx)
		if err != nil {
			return err
		}
		adminCount := 0
		for _, u := range allUsers {
			if u.Role == user.RoleAdmin && u.Enabled {
				adminCount++
			}
		}
		if adminCount <= 1 {
			return ErrCannotDemoteLastAdmin
		}
	}

	// Revoke active sessions so long-lived WebSocket connections cannot retain stale grants.
	if err := s.sessionRepo.DeleteByUserID(ctx, targetUserID); err != nil {
		return fmt.Errorf("auth: revoke member sessions before role update: %w", err)
	}
	if err := s.userRepo.UpdateRole(ctx, targetUserID, newRole); err != nil {
		return fmt.Errorf("auth: update role: %w", err)
	}

	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorLocalUser,
		ActorID:    adminID,
		Action:     "family.role_updated",
		TargetType: "user",
		TargetID:   targetUserID,
		Payload:    fmt.Sprintf(`{"old_role":%q,"new_role":%q}`, string(target.Role), string(newRole)),
		CreatedAt:  time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("auth: audit critical operation: %w", err)
	}

	return nil
}

// UpdateFamilyMemberPermissions replaces a member's granular access policy.
func (s *Service) UpdateFamilyMemberPermissions(ctx context.Context, adminID, targetUserID string, permissions *user.UserPermissions) error {
	if permissions == nil {
		return fmt.Errorf("auth: permissions are required")
	}
	if adminID == targetUserID {
		return fmt.Errorf("auth: administrators cannot restrict their own account")
	}
	target, err := s.userRepo.GetByID(ctx, targetUserID)
	if err != nil {
		return err
	}
	if target.Role == user.RoleAdmin {
		return fmt.Errorf("auth: administrator permissions are fixed")
	}
	permissions.UserID = targetUserID
	permissions.Role = target.Role
	// Revoke existing sessions before changing grants; clients must reconnect with the new policy.
	if err := s.sessionRepo.DeleteByUserID(ctx, targetUserID); err != nil {
		return fmt.Errorf("auth: revoke member sessions before permission update: %w", err)
	}
	if err := s.userRepo.UpdatePermissions(ctx, targetUserID, permissions); err != nil {
		return fmt.Errorf("auth: update member permissions: %w", err)
	}
	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorLocalUser,
		ActorID:    adminID,
		Action:     "family.permissions_updated",
		TargetType: "user",
		TargetID:   targetUserID,
		Payload: fmt.Sprintf(`{"role":%q,"allowed_areas":%d,"allowed_entities":%d,"allowed_views":%d,"can_control_devices":%t,"can_manage_automations":%t,"can_manage_settings":%t,"can_view_cameras":%t}`,
			string(target.Role), len(permissions.AllowedAreaIDs), len(permissions.AllowedEntityIDs), len(permissions.AllowedViews),
			permissions.CanControlDevices, permissions.CanManageAutomations, permissions.CanManageSettings, permissions.CanViewCameras),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("auth: audit critical operation: %w", err)
	}
	return nil
}

// RemoveFamilyMember deletes a family member account and revokes active sessions.
func (s *Service) RemoveFamilyMember(ctx context.Context, adminID, targetUserID string) error {
	if adminID == targetUserID {
		return ErrCannotRemoveSelf
	}

	target, err := s.userRepo.GetByID(ctx, targetUserID)
	if err != nil {
		return err
	}

	if target.Role == user.RoleAdmin {
		allUsers, err := s.userRepo.List(ctx)
		if err != nil {
			return err
		}
		adminCount := 0
		for _, u := range allUsers {
			if u.Role == user.RoleAdmin && u.Enabled {
				adminCount++
			}
		}
		if adminCount <= 1 {
			return ErrCannotRemoveLastAdmin
		}
	}

	// Revoke sessions
	_ = s.sessionRepo.DeleteByUserID(ctx, targetUserID)

	// Remove user
	if err := s.userRepo.Delete(ctx, targetUserID); err != nil {
		return fmt.Errorf("auth: delete user: %w", err)
	}

	if err := s.auditRepo.Record(ctx, &audit.Entry{
		ActorType:  audit.ActorLocalUser,
		ActorID:    adminID,
		Action:     "family.member_removed",
		TargetType: "user",
		TargetID:   targetUserID,
		Payload:    fmt.Sprintf(`{"username":%q,"role":%q}`, target.Username, string(target.Role)),
		CreatedAt:  time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("auth: audit critical operation: %w", err)
	}

	return nil
}
