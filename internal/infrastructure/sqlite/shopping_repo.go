package sqlite

import (
	"context"
	"database/sql"
	"fmt"\n\t"log"
	"strings"
	"time"

	domainShop "github.com/domus-hub/domus/internal/domain/shopping"
	"github.com/google/uuid"
)

// ShoppingRepository implements shopping.Repository for SQLite.
type ShoppingRepository struct {
	db *sql.DB
}

// NewShoppingRepository creates a new SQLite-backed ShoppingRepository.
func NewShoppingRepository(db *sql.DB) *ShoppingRepository {
	// Older databases gain this optional field here. The identity-index
	// migration intentionally creates only the index table; we backfill after
	// this compatibility step so new and upgraded databases follow one path.
	if _, err := db.Exec(`ALTER TABLE shopping_items ADD COLUMN supermarket TEXT DEFAULT ''`); err != nil {
		if !strings.Contains(strings.ToLower(err.Error()), "duplicate column name: supermarket") {
			log.Printf("sqlite: could not ensure shopping_items.supermarket column: %v", err)
		}
	}
	repository := &ShoppingRepository{db: db}
	if err := repository.backfillIntakeIdentities(context.Background()); err != nil {
		log.Printf("sqlite: could not backfill shopping intake identities: %v", err)
	}
	return repository
}

func (r *ShoppingRepository) backfillIntakeIdentities(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, category, COALESCE(supermarket, '')
		FROM shopping_items WHERE completed = 0
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil { return err }
	type row struct {
		id, name, category, supermarket string
	}
	var records []row
	for rows.Next() {
		var record row
		if err := rows.Scan(&record.id, &record.name, &record.category, &record.supermarket); err != nil {
			_ = rows.Close()
			return err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil { return err }
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer func() { _ = tx.Rollback() }()
	for _, record := range records {
		item := &domainShop.Item{
			ID: record.id,
			Name: record.name,
			Category: domainShop.Category(record.category),
			Supermarket: record.supermarket,
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO shopping_item_intake_keys (identity_key, shopping_item_id)
			VALUES (?, ?)
		`, domainShop.ItemIdentity(item), item.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveItem inserts or updates a shopping list item.
func (r *ShoppingRepository) SaveItem(ctx context.Context, item *domainShop.Item) error {
	if item.ID == "" { item.ID = "shop_" + uuid.NewString()[:8] }
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() { item.CreatedAt = now }
	var completedAtStr *string
	if item.CompletedAt != nil {
		value := item.CompletedAt.Format(time.RFC3339)
		completedAtStr = &value
	}
	completedInt := 0
	if item.Completed { completedInt = 1 }
	query := `
		INSERT INTO shopping_items (id, name, quantity, category, supermarket, completed, added_by, completed_by, created_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			quantity = excluded.quantity,
			category = excluded.category,
			supermarket = excluded.supermarket,
			completed = excluded.completed,
			added_by = excluded.added_by,
			completed_by = excluded.completed_by,
			completed_at = excluded.completed_at
	`
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, query, item.ID, item.Name, item.Quantity, string(item.Category),
		item.Supermarket, completedInt, item.AddedBy, item.CompletedBy,
		item.CreatedAt.Format(time.RFC3339), completedAtStr)
	if err != nil { return fmt.Errorf("sqlite: failed to save shopping item: %w", err) }
	if _, err = tx.ExecContext(ctx, `DELETE FROM shopping_item_intake_keys WHERE shopping_item_id = ?`, item.ID); err != nil {
		return fmt.Errorf("sqlite: failed to refresh shopping identity: %w", err)
	}
	if !item.Completed {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO shopping_item_intake_keys (identity_key, shopping_item_id) VALUES (?, ?)
		`, domainShop.ItemIdentity(item), item.ID)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique constraint failed: shopping_item_intake_keys.identity_key") {
				return domainShop.ErrDuplicateItem
			}
			return fmt.Errorf("sqlite: failed to index shopping item identity: %w", err)
		}
	}
	if err := tx.Commit(); err != nil { return fmt.Errorf("sqlite: failed to commit shopping item: %w", err) }
	return nil
}

// IntakeItem inserts a new active item or atomically increments the existing item
// sharing its canonical product/category/store identity.
func (r *ShoppingRepository) IntakeItem(ctx context.Context, item *domainShop.Item) (*domainShop.Item, bool, error) {
	if item == nil || strings.TrimSpace(item.Name) == "" { return nil, false, domainShop.ErrInvalidItem }
	if item.ID == "" { item.ID = "shop_" + uuid.NewString()[:8] }
	if item.CreatedAt.IsZero() { item.CreatedAt = time.Now().UTC() }
	identity := domainShop.ItemIdentity(item)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return nil, false, err }
	defer func() { _ = tx.Rollback() }()
	var existingID string
	err = tx.QueryRowContext(ctx, `SELECT shopping_item_id FROM shopping_item_intake_keys WHERE identity_key = ?`, identity).Scan(&existingID)
	if err == nil {
		existing, scanErr := scanShoppingItem(tx.QueryRowContext(ctx, `
			SELECT id, name, quantity, category, COALESCE(supermarket, ''), completed, added_by,
			       completed_by, created_at, completed_at
			FROM shopping_items WHERE id = ?
		`, existingID))
		if scanErr != nil { return nil, false, scanErr }
		merged, changed := domainShop.MergeQuantities(existing.Quantity, item.Quantity)
		if changed {
			_, err = tx.ExecContext(ctx, `UPDATE shopping_items SET quantity = ? WHERE id = ?`, merged, existing.ID)
			if err != nil { return nil, false, err }
			existing.Quantity = merged
		}
		if err := tx.Commit(); err != nil { return nil, false, err }
		return existing, false, nil
	}
	if err != sql.ErrNoRows { return nil, false, err }

	var completedAtStr *string
	if item.CompletedAt != nil { value := item.CompletedAt.Format(time.RFC3339); completedAtStr = &value }
	completedInt := 0
	if item.Completed { completedInt = 1 }
	_, err = tx.ExecContext(ctx, `
		INSERT INTO shopping_items (id, name, quantity, category, supermarket, completed, added_by, completed_by, created_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.Name, item.Quantity, string(item.Category), item.Supermarket, completedInt,
		item.AddedBy, item.CompletedBy, item.CreatedAt.Format(time.RFC3339), completedAtStr)
	if err != nil { return nil, false, fmt.Errorf("sqlite: failed to insert shopping item: %w", err) }
	if !item.Completed {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO shopping_item_intake_keys (identity_key, shopping_item_id) VALUES (?, ?)
		`, identity, item.ID)
		if err != nil { return nil, false, err }
	}
	if err := tx.Commit(); err != nil { return nil, false, err }
	return item, true, nil
}


// GetItem retrieves a shopping item by ID.
func (r *ShoppingRepository) GetItem(ctx context.Context, id string) (*domainShop.Item, error) {
	return scanShoppingItem(r.db.QueryRowContext(ctx, `
		SELECT id, name, quantity, category, COALESCE(supermarket, ''), completed, added_by,
		       completed_by, created_at, completed_at
		FROM shopping_items WHERE id = ?
	`, id))
}

type shoppingRowScanner interface { Scan(dest ...any) error }

func scanShoppingItem(row shoppingRowScanner) (*domainShop.Item, error) {
	var (
		item domainShop.Item
		category string
		completed int
		createdAt string
		completedAt sql.NullString
		completedBy sql.NullString
		quantity sql.NullString
	)
	if err := row.Scan(&item.ID, &item.Name, &quantity, &category, &item.Supermarket,
		&completed, &item.AddedBy, &completedBy, &createdAt, &completedAt); err != nil {
		if err == sql.ErrNoRows { return nil, domainShop.ErrItemNotFound }
		return nil, fmt.Errorf("sqlite: failed to scan shopping item: %w", err)
	}
	item.Quantity = quantity.String
	item.Category = domainShop.Category(category)
	item.Completed = completed == 1
	if completedBy.Valid { item.CompletedBy = &completedBy.String }
	if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil { item.CreatedAt = parsed }
	if completedAt.Valid {
		if parsed, err := time.Parse(time.RFC3339, completedAt.String); err == nil { item.CompletedAt = &parsed }
	}
	return &item, nil
}

// ListItems returns all shopping list items.
func (r *ShoppingRepository) ListItems(ctx context.Context) ([]*domainShop.Item, error) {
	query := `
		SELECT id, name, quantity, category, COALESCE(supermarket, ''), completed, added_by, completed_by, created_at, completed_at
		FROM shopping_items
		ORDER BY completed ASC, created_at DESC
	`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("sqlite: failed to list shopping items: %w", err)
	}
	defer rows.Close()

	var items []*domainShop.Item
	for rows.Next() {
		var (
			item           domainShop.Item
			categoryStr    string
			completedInt   int
			createdAtStr   string
			completedAtStr sql.NullString
			completedBy    sql.NullString
			quantity       sql.NullString
		)
		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&quantity,
			&categoryStr,
			&item.Supermarket,
			&completedInt,
			&item.AddedBy,
			&completedBy,
			&createdAtStr,
			&completedAtStr,
		); err != nil {
			return nil, fmt.Errorf("sqlite: scan error in shopping list: %w", err)
		}
		item.Category = domainShop.Category(categoryStr)
		item.Completed = completedInt == 1
		item.Quantity = quantity.String
		if completedBy.Valid {
			item.CompletedBy = &completedBy.String
		}
		if t, err := time.Parse(time.RFC3339, createdAtStr); err == nil {
			item.CreatedAt = t
		}
		if completedAtStr.Valid {
			if t, err := time.Parse(time.RFC3339, completedAtStr.String); err == nil {
				item.CompletedAt = &t
			}
		}
		items = append(items, &item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: rows error in shopping list: %w", err)
	}

	if items == nil {
		items = []*domainShop.Item{}
	}
	return items, nil
}

// DeleteItem removes an item by ID.
func (r *ShoppingRepository) DeleteItem(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM shopping_item_intake_keys WHERE shopping_item_id = ?`, id); err != nil {
		return fmt.Errorf("sqlite: failed to remove shopping identity: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM shopping_items WHERE id = ?`, id)
	if err != nil { return fmt.Errorf("sqlite: failed to delete shopping item: %w", err) }
	n, _ := res.RowsAffected()
	if n == 0 { return domainShop.ErrItemNotFound }
	return tx.Commit()
}

// ClearCompleted removes all completed items and returns the number of deleted records.
func (r *ShoppingRepository) ClearCompleted(ctx context.Context) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return 0, err }
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM shopping_item_intake_keys WHERE shopping_item_id IN (SELECT id FROM shopping_items WHERE completed = 1)`); err != nil {
		return 0, fmt.Errorf("sqlite: failed to clear shopping identities: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM shopping_items WHERE completed = 1`)
	if err != nil { return 0, fmt.Errorf("sqlite: failed to clear completed shopping items: %w", err) }
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil { return 0, err }
	return int(n), nil
}
