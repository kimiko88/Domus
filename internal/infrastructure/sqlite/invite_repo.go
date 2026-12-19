// Package sqlite provides SQLite repository implementations for Domus domain entities.
package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/domus-hub/domus/internal/domain/user"
)

// InviteRepository implements user.InviteRepository for SQLite.
type InviteRepository struct {
	db *sql.DB
}

// NewInviteRepository constructs an InviteRepository.
func NewInviteRepository(db *sql.DB) *InviteRepository {
	return &InviteRepository{db: db}
}

// hashInviteToken derives the at-rest invite identifier (SEC-09): only
// SHA-256(token) is stored, so a leaked DB does not yield usable invites.
// Legacy plaintext invites stop validating after upgrade (fail closed).
func hashInviteToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Create inserts a new family invitation record. The plaintext token stays on
// the caller's struct for one-time display; only its hash is persisted.
func (r *InviteRepository) Create(ctx context.Context, inv *user.FamilyInvite) error {
	query := `
		INSERT INTO family_invites (
			id, token, role, created_by_user_id, expires_at, used_at, used_by_user_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?);
	`
	var usedAtStr *string
	if inv.UsedAt != nil {
		s := inv.UsedAt.UTC().Format(time.RFC3339)
		usedAtStr = &s
	}

	_, err := r.db.ExecContext(ctx, query,
		inv.ID,
		hashInviteToken(inv.Token),
		string(inv.Role),
		inv.CreatedByUserID,
		inv.ExpiresAt.UTC().Format(time.RFC3339),
		usedAtStr,
		inv.UsedByUserID,
		inv.CreatedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("sqlite: failed to insert family invite: %w", err)
	}
	return nil
}

// GetByToken retrieves an invitation by its unique secret token string.
func (r *InviteRepository) GetByToken(ctx context.Context, token string) (*user.FamilyInvite, error) {
	query := `
		SELECT id, token, role, created_by_user_id, expires_at, used_at, used_by_user_id, created_at
		FROM family_invites
		WHERE token = ?;
	`
	row := r.db.QueryRowContext(ctx, query, hashInviteToken(token))
	return r.scanInvite(row)
}

// GetByID retrieves an invitation by its UUID.
func (r *InviteRepository) GetByID(ctx context.Context, id string) (*user.FamilyInvite, error) {
	query := `
		SELECT id, token, role, created_by_user_id, expires_at, used_at, used_by_user_id, created_at
		FROM family_invites
		WHERE id = ?;
	`
	row := r.db.QueryRowContext(ctx, query, id)
	return r.scanInvite(row)
}

// ListActive returns all unconsumed, non-expired family invitations.
func (r *InviteRepository) ListActive(ctx context.Context) ([]*user.FamilyInvite, error) {
	query := `
		SELECT id, token, role, created_by_user_id, expires_at, used_at, used_by_user_id, created_at
		FROM family_invites
		WHERE used_at IS NULL AND expires_at > (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		ORDER BY created_at DESC;
	`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list active invites: %w", err)
	}
	defer rows.Close()

	var invites []*user.FamilyInvite
	for rows.Next() {
		inv, err := r.scanInviteRow(rows)
		if err != nil {
			return nil, err
		}
		invites = append(invites, inv)
	}
	return invites, nil
}

// MarkUsed flags an invitation as consumed by a specific newly registered user.
func (r *InviteRepository) MarkUsed(ctx context.Context, id string, usedByUserID string, usedAt time.Time) error {
	query := `
		UPDATE family_invites
		SET used_at = ?, used_by_user_id = ?
		WHERE id = ? AND used_at IS NULL;
	`
	res, err := r.db.ExecContext(ctx, query, usedAt.UTC().Format(time.RFC3339), usedByUserID, id)
	if err != nil {
		return fmt.Errorf("sqlite: mark invite used: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return user.ErrInviteUsed
	}
	return nil
}

// Delete permanently removes an invitation record.
func (r *InviteRepository) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM family_invites WHERE id = ?;`
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("sqlite: delete invite: %w", err)
	}
	return nil
}

func (r *InviteRepository) scanInvite(row *sql.Row) (*user.FamilyInvite, error) {
	var (
		inv          user.FamilyInvite
		roleStr      string
		createdByID  sql.NullString
		expiresAt    string
		usedAt       sql.NullString
		usedByUserID sql.NullString
		createdAt    string
	)

	err := row.Scan(
		&inv.ID,
		&inv.Token,
		&roleStr,
		&createdByID,
		&expiresAt,
		&usedAt,
		&usedByUserID,
		&createdAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, user.ErrInviteNotFound
		}
		return nil, fmt.Errorf("sqlite: scan invite: %w", err)
	}

	inv.Token = "" // stored hash is never exposed
	inv.Token = "" // stored hash is never exposed
	inv.Role = user.Role(roleStr)
	if createdByID.Valid {
		inv.CreatedByUserID = createdByID.String
	}
	if parsed, err := time.Parse(time.RFC3339, expiresAt); err == nil {
		inv.ExpiresAt = parsed
	}
	if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
		inv.CreatedAt = parsed
	}
	if usedAt.Valid {
		if parsed, err := time.Parse(time.RFC3339, usedAt.String); err == nil {
			inv.UsedAt = &parsed
		}
	}
	if usedByUserID.Valid {
		inv.UsedByUserID = &usedByUserID.String
	}

	return &inv, nil
}

func (r *InviteRepository) scanInviteRow(rows *sql.Rows) (*user.FamilyInvite, error) {
	var (
		inv          user.FamilyInvite
		roleStr      string
		createdByID  sql.NullString
		expiresAt    string
		usedAt       sql.NullString
		usedByUserID sql.NullString
		createdAt    string
	)

	err := rows.Scan(
		&inv.ID,
		&inv.Token,
		&roleStr,
		&createdByID,
		&expiresAt,
		&usedAt,
		&usedByUserID,
		&createdAt,
	)
	if err != nil {
		return nil, fmt.Errorf("sqlite: scan invite row: %w", err)
	}

	inv.Token = "" // stored hash is never exposed
	inv.Role = user.Role(roleStr)
	if createdByID.Valid {
		inv.CreatedByUserID = createdByID.String
	}
	if parsed, err := time.Parse(time.RFC3339, expiresAt); err == nil {
		inv.ExpiresAt = parsed
	}
	if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
		inv.CreatedAt = parsed
	}
	if usedAt.Valid {
		if parsed, err := time.Parse(time.RFC3339, usedAt.String); err == nil {
			inv.UsedAt = &parsed
		}
	}
	if usedByUserID.Valid {
		inv.UsedByUserID = &usedByUserID.String
	}

	return &inv, nil
}

// ConsumeInviteAndCreateUser atomically consumes an invite and creates the
// account in a single transaction (SEC-09): the user row is inserted first
// (foreign key from used_by_user_id), then the invite is conditionally marked
// used; if that affects no row the whole transaction rolls back, so a losing
// racer never keeps an account.
func (r *InviteRepository) ConsumeInviteAndCreateUser(ctx context.Context, inviteID string, u *user.User, usedAt time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin invite consumption: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	permissions := u.Permissions
	if permissions == nil {
		permissions = user.DefaultPermissions(u.ID, u.Role)
	}
	permissions.UserID = u.ID
	permissions.Role = u.Role
	permissionsJSON, err := json.Marshal(permissions)
	if err != nil {
		return fmt.Errorf("sqlite: marshal user permissions: %w", err)
	}
	var email *string
	if u.Email != "" {
		email = &u.Email
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, username, email, password_hash, role, enabled, is_guest, guest_expires_at, pin_code, kiosk_mode, created_at, updated_at, permissions_json)
		VALUES (?, ?, ?, ?, ?, 1, 0, NULL, NULL, 0, ?, ?, ?);
	`, u.ID, u.Username, email, u.PasswordHash, string(u.Role),
		u.CreatedAt.UTC().Format(time.RFC3339), u.UpdatedAt.UTC().Format(time.RFC3339),
		string(permissionsJSON)); err != nil {
		return fmt.Errorf("sqlite: create invited user: %w", err)
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE family_invites
		SET used_at = ?, used_by_user_id = ?
		WHERE id = ? AND used_at IS NULL AND expires_at > ?;
	`, usedAt.UTC().Format(time.RFC3339), u.ID, inviteID, usedAt.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("sqlite: consume invite: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return user.ErrInviteUsed // rollback removes the just-inserted user
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit invite consumption: %w", err)
	}
	return nil
}
