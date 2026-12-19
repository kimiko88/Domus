// Package sqlite provides audit log repository implementations for SQLite.
package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/domain/audit"
)

// AuditRepository implements audit.Repository for SQLite.
type AuditRepository struct {
	db *sql.DB
}

// NewAuditRepository constructs an AuditRepository.
func NewAuditRepository(db *sql.DB) *AuditRepository {
	return &AuditRepository{db: db}
}

// genesisHash anchors the first chained entry.
const genesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

// auditEntryHash hashes prev + canonical length-prefixed fields, so any
// later edit, deletion or reordering of chained rows breaks verification.
func auditEntryHash(prev string, e *audit.Entry, payload, createdAt string) string {
	h := sha256.New()
	for _, field := range []string{prev, string(e.ActorType), e.ActorID, e.Action, e.TargetType, e.TargetID, payload, createdAt} {
		fmt.Fprintf(h, "%d:%s|", len(field), field)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Record inserts a new audit entry linked into the hash chain. The
// read-last-hash + insert runs under BEGIN IMMEDIATE so concurrent
// writers cannot fork the chain.
func (r *AuditRepository) Record(ctx context.Context, entry *audit.Entry) error {
	payload := entry.Payload
	if payload == "" {
		payload = "{}"
	}
	createdAt := entry.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	createdStr := createdAt.UTC().Format(time.RFC3339Nano)
	entry.CreatedAt = createdAt
	entry.Payload = payload

	conn, err := r.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: audit conn: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("sqlite: audit begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	prev, err := chainHead(ctx, conn)
	if err != nil {
		return err
	}
	entry.PrevHash = prev
	entry.EntryHash = auditEntryHash(prev, entry, payload, createdStr)
	var actorID, targetType, targetID *string
	if entry.ActorID != "" {
		actorID = &entry.ActorID
	}
	if entry.TargetType != "" {
		targetType = &entry.TargetType
	}
	if entry.TargetID != "" {
		targetID = &entry.TargetID
	}
	res, err := conn.ExecContext(ctx, `
		INSERT INTO audit_log (actor_type, actor_id, action, target_type, target_id, payload, created_at, prev_hash, entry_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);`,
		string(entry.ActorType), actorID, entry.Action, targetType, targetID,
		payload, createdStr, entry.PrevHash, entry.EntryHash)
	if err != nil {
		return fmt.Errorf("sqlite: failed to record audit entry: %w", err)
	}
	if id, err := res.LastInsertId(); err == nil {
		entry.ID = id
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("sqlite: audit commit: %w", err)
	}
	committed = true
	return nil
}

type auditQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// chainHead returns the hash the next entry must link to: last entry
// hash, else an anchor over the last legacy row, else the purge
// checkpoint, else genesis.
func chainHead(ctx context.Context, q auditQuerier) (string, error) {
	var entryHash, actorType, action, payload, createdAt string
	var actorID, targetType, targetID sql.NullString
	err := q.QueryRowContext(ctx, `SELECT entry_hash, actor_type, actor_id, action, target_type, target_id, payload, created_at
		FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&entryHash, &actorType, &actorID, &action, &targetType, &targetID, &payload, &createdAt)
	if err == nil {
		if entryHash != "" {
			return entryHash, nil
		}
		legacy := &audit.Entry{ActorType: audit.ActorType(actorType), ActorID: actorID.String, Action: action, TargetType: targetType.String, TargetID: targetID.String}
		return auditEntryHash(genesisHash, legacy, payload, createdAt), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("sqlite: audit chain head: %w", err)
	}
	var checkpoint string
	err = q.QueryRowContext(ctx, `SELECT last_purged_hash FROM audit_chain_checkpoint WHERE id = 1`).Scan(&checkpoint)
	if err == nil && checkpoint != "" {
		return checkpoint, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) && !strings.Contains(err.Error(), "no such table") {
		return "", fmt.Errorf("sqlite: audit checkpoint: %w", err)
	}
	return genesisHash, nil
}

// VerifyChain recomputes the whole chain. It returns the number of
// verified chained entries and the number of legacy (pre-chain,
// unverifiable) entries. Any edit/deletion/reorder of chained rows, or
// a purge without checkpoint, is an error.
func (r *AuditRepository) VerifyChain(ctx context.Context) (int, int, error) {
	var checkpoint string
	err := r.db.QueryRowContext(ctx, `SELECT last_purged_hash FROM audit_chain_checkpoint WHERE id = 1`).Scan(&checkpoint)
	if err != nil && !errors.Is(err, sql.ErrNoRows) && !strings.Contains(err.Error(), "no such table") {
		return 0, 0, fmt.Errorf("sqlite: audit checkpoint: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, actor_type, actor_id, action, target_type, target_id, payload, created_at, prev_hash, entry_hash
		FROM audit_log ORDER BY id ASC`)
	if err != nil {
		return 0, 0, fmt.Errorf("sqlite: audit verify query: %w", err)
	}
	defer rows.Close()
	verified, legacy := 0, 0
	expectedPrev := genesisHash
	if checkpoint != "" {
		expectedPrev = checkpoint
	}
	var lastLegacy *audit.Entry
	var lastLegacyPayload, lastLegacyCreated string
	seenChained := false
	for rows.Next() {
		var e audit.Entry
		var actorType, payload, createdAt string
		var actorID, targetType, targetID sql.NullString
		if err := rows.Scan(&e.ID, &actorType, &actorID, &e.Action, &targetType, &targetID, &payload, &createdAt, &e.PrevHash, &e.EntryHash); err != nil {
			return verified, legacy, fmt.Errorf("sqlite: audit verify scan: %w", err)
		}
		e.ActorType = audit.ActorType(actorType)
		e.ActorID, e.TargetType, e.TargetID = actorID.String, targetType.String, targetID.String
		if e.EntryHash == "" {
			if seenChained {
				return verified, legacy, fmt.Errorf("sqlite: audit chain broken: unhashed entry %d after chained entries", e.ID)
			}
			legacy++
			clone := e
			lastLegacy, lastLegacyPayload, lastLegacyCreated = &clone, payload, createdAt
			continue
		}
		if !seenChained && lastLegacy != nil {
			expectedPrev = auditEntryHash(genesisHash, lastLegacy, lastLegacyPayload, lastLegacyCreated)
		}
		seenChained = true
		if e.PrevHash != expectedPrev {
			return verified, legacy, fmt.Errorf("sqlite: audit chain broken at entry %d: prev_hash mismatch (edited, deleted or reordered history)", e.ID)
		}
		if auditEntryHash(e.PrevHash, &e, payload, createdAt) != e.EntryHash {
			return verified, legacy, fmt.Errorf("sqlite: audit chain broken at entry %d: entry_hash mismatch (row edited)", e.ID)
		}
		expectedPrev = e.EntryHash
		verified++
	}
	return verified, legacy, rows.Err()
}

// List returns the latest audit entries up to the specified limit.
func (r *AuditRepository) List(ctx context.Context, limit int) ([]*audit.Entry, error) {
	if limit <= 0 {
		limit = 50
	}

	query := `
		SELECT id, actor_type, actor_id, action, target_type, target_id, payload, created_at, prev_hash, entry_hash
		FROM audit_log
		ORDER BY id DESC
		LIMIT ?;
	`
	rows, err := r.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: failed to list audit entries: %w", err)
	}
	defer rows.Close()

	var entries []*audit.Entry
	for rows.Next() {
		var (
			e          audit.Entry
			actorType  string
			actorID    sql.NullString
			targetType sql.NullString
			targetID   sql.NullString
			createdAt  string
		)

		err := rows.Scan(
			&e.ID,
			&actorType,
			&actorID,
			&e.Action,
			&targetType,
			&targetID,
			&e.Payload,
			&createdAt,
			&e.PrevHash,
			&e.EntryHash,
		)
		if err != nil {
			return nil, fmt.Errorf("sqlite: scan audit entry: %w", err)
		}

		e.ActorType = audit.ActorType(actorType)
		if actorID.Valid {
			e.ActorID = actorID.String
		}
		if targetType.Valid {
			e.TargetType = targetType.String
		}
		if targetID.Valid {
			e.TargetID = targetID.String
		}
		if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
			e.CreatedAt = parsed
		}

		entries = append(entries, &e)
	}

	return entries, rows.Err()
}

// PurgeOlderThan deletes all audit log entries prior to the cutoff timestamp.
// ListPage returns one descending page of audit events without loading the complete log.
func (r *AuditRepository) ListPage(ctx context.Context, limit, offset int) ([]*audit.Entry, int, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log").Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("sqlite: failed to count audit entries: %w", err)
	}
	if limit != 10 && limit != 25 && limit != 100 {
		limit = 25
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, actor_type, actor_id, action, target_type, target_id, payload, created_at, prev_hash, entry_hash
		FROM audit_log
		ORDER BY id DESC
		LIMIT ? OFFSET ?;
	`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("sqlite: failed to list audit page: %w", err)
	}
	defer rows.Close()

	entries := make([]*audit.Entry, 0, limit)
	for rows.Next() {
		var entry audit.Entry
		var actorType string
		var actorID, targetType, targetID sql.NullString
		var createdAt string
		if err := rows.Scan(
			&entry.ID, &actorType, &actorID, &entry.Action,
			&targetType, &targetID, &entry.Payload, &createdAt, &entry.PrevHash, &entry.EntryHash,
		); err != nil {
			return nil, 0, fmt.Errorf("sqlite: scan audit entry: %w", err)
		}
		entry.ActorType = audit.ActorType(actorType)
		if actorID.Valid {
			entry.ActorID = actorID.String
		}
		if targetType.Valid {
			entry.TargetType = targetType.String
		}
		if targetID.Valid {
			entry.TargetID = targetID.String
		}
		if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
			entry.CreatedAt = parsed
		}
		entries = append(entries, &entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// PurgeOlderThan deletes entries older than cutoff while recording a
// checkpoint anchor (hash of the newest purged entry) in the same
// transaction, so the surviving chain still verifies end to end.
func (r *AuditRepository) PurgeOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	cutoffStr := cutoff.UTC().Format(time.RFC3339)
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	var anchor string
	var actorType, action, payload, createdAt string
	var actorID, targetType, targetID sql.NullString
	err = conn.QueryRowContext(ctx, `SELECT entry_hash, actor_type, actor_id, action, target_type, target_id, payload, created_at
		FROM audit_log WHERE created_at < ? ORDER BY id DESC LIMIT 1`, cutoffStr).
		Scan(&anchor, &actorType, &actorID, &action, &targetType, &targetID, &payload, &createdAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("sqlite: audit purge anchor: %w", err)
	}
	if err == nil && anchor == "" {
		legacy := &audit.Entry{ActorType: audit.ActorType(actorType), ActorID: actorID.String, Action: action, TargetType: targetType.String, TargetID: targetID.String}
		anchor = auditEntryHash(genesisHash, legacy, payload, createdAt)
	}
	res, err := conn.ExecContext(ctx, `DELETE FROM audit_log WHERE created_at < ?;`, cutoffStr)
	if err != nil {
		return 0, fmt.Errorf("sqlite: failed to purge audit log: %w", err)
	}
	n, _ := res.RowsAffected()
	if n > 0 && anchor != "" {
		if _, err := conn.ExecContext(ctx, `INSERT INTO audit_chain_checkpoint (id, last_purged_hash, purged_count, updated_at)
			VALUES (1, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET last_purged_hash = excluded.last_purged_hash,
				purged_count = audit_chain_checkpoint.purged_count + excluded.purged_count,
				updated_at = excluded.updated_at`,
			anchor, n, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return 0, fmt.Errorf("sqlite: audit purge checkpoint: %w", err)
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return 0, err
	}
	committed = true
	return n, nil
}
