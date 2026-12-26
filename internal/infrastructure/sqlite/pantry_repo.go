// Package sqlite provides SQLite persistence for household pantry inventory, recipes, and meal plans.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"time"

	domain "github.com/domus-hub/domus/internal/domain/pantry"
	"github.com/google/uuid"
)

// PantryRepository implements domain.Repository using SQLite.
type PantryRepository struct {
	db *sql.DB
}

// NewPantryRepository constructs a new PantryRepository.
func NewPantryRepository(db *sql.DB) *PantryRepository {
	return &PantryRepository{db: db}
}

// pantryIntakeIdentity intentionally includes the lot's unit, storage location,
// and expiry date: the same product can have multiple independent lots.
func pantryIntakeIdentity(item *domain.PantryItem) string {
	expiry := ""
	if item.ExpirationDate != nil { expiry = strings.TrimSpace(*item.ExpirationDate) }
	location := strings.ToLower(strings.TrimSpace(string(item.Location)))
	switch location {
	case "dispensa": location = "pantry"
	case "frigo": location = "fridge"
	case "cantina": location = "cellar"
	}
	if item.Barcode != nil && strings.TrimSpace(*item.Barcode) != "" {
		return "code:" + strings.ToLower(strings.TrimSpace(*item.Barcode)) + "|" + string(item.Unit) + "|" + location + "|" + expiry
	}
	name := strings.ToLower(strings.TrimSpace(item.Name))
	return "item:" + name + "|" + string(item.Category) + "|" + string(item.Unit) + "|" + location + "|" + expiry
}

// IntakePantryItem atomically merges an incoming stock lot into the canonical record,
// or creates a new lot when its expiry/location identity differs.
func (r *PantryRepository) IntakePantryItem(ctx context.Context, item *domain.PantryItem) (*domain.PantryItem, bool, error) {
	if item == nil || (item.Barcode != nil && strings.TrimSpace(*item.Barcode) == "") {
		return nil, false, domain.ErrInvalidBarcode
	}
	if item.ID == "" { item.ID = "pantry_" + uuid.NewString() }
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() { item.CreatedAt = now }
	item.UpdatedAt = now
	if !item.UnitCostProvided && item.UnitCost <= 0 && item.Cost > 0 && item.Quantity > 0 {
		item.UnitCost = item.Cost / item.Quantity
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return nil, false, err }
	defer func() { _ = tx.Rollback() }()

	identity := pantryIntakeIdentity(item)
	var existingID string
	err = tx.QueryRowContext(ctx, `SELECT pantry_item_id FROM pantry_intake_keys WHERE identity_key = ?`, identity).Scan(&existingID)
	if err == nil {
		existing, getErr := scanPantryItem(tx.QueryRowContext(ctx, `
			SELECT id, name, category, quantity, unit, min_threshold, expiration_date, location,
			       barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
			FROM pantry_items WHERE id = ?
		`, existingID))
		if getErr != nil { return nil, false, getErr }
		if existing.Unit != item.Unit { return nil, false, domain.ErrPantryCodeUnitConflict }
		newQuantity := existing.Quantity + item.Quantity
		if math.IsNaN(newQuantity) || math.IsInf(newQuantity, 0) || newQuantity > 1000000 {
			return nil, false, domain.ErrInvalidQuantity
		}
		addedCost := item.Cost
		if item.UnitCostProvided {
			addedCost = item.UnitCost * item.Quantity
		} else if addedCost == 0 {
			addedCost = existing.UnitCost * item.Quantity
		}
		newCost := existing.Cost + addedCost
		if math.IsNaN(newCost) || math.IsInf(newCost, 0) || newCost < 0 {
			return nil, false, domain.ErrInvalidPantryCost
		}
		newUnitCost := existing.UnitCost
		if newQuantity > 0 && newCost > 0 { newUnitCost = newCost / newQuantity }
		_, err = tx.ExecContext(ctx, `
			UPDATE pantry_items SET quantity = ?, cost = ?, unit_cost = ?, updated_at = ? WHERE id = ?
		`, newQuantity, newCost, newUnitCost, now.Format(time.RFC3339), existing.ID)
		if err != nil { return nil, false, err }
		updated, err := scanPantryItem(tx.QueryRowContext(ctx, `
			SELECT id, name, category, quantity, unit, min_threshold, expiration_date, location,
			       barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
			FROM pantry_items WHERE id = ?
		`, existing.ID))
		if err != nil { return nil, false, err }
		if err := tx.Commit(); err != nil { return nil, false, err }
		return updated, false, nil
	}
	if err != sql.ErrNoRows { return nil, false, err }

	// A barcode cannot silently refer to different measurement units across lots.
	if item.Barcode != nil {
		prefix := "code:" + strings.ToLower(strings.TrimSpace(*item.Barcode)) + "|"
		rows, queryErr := tx.QueryContext(ctx, `
			SELECT identity_key FROM pantry_intake_keys
			WHERE substr(identity_key, 1, ?) = ?
		`, len([]rune(prefix)), prefix)
		if queryErr != nil { return nil, false, queryErr }
		for rows.Next() {
			var existingIdentity string
			if scanErr := rows.Scan(&existingIdentity); scanErr != nil {
				_ = rows.Close()
				return nil, false, scanErr
			}
			parts := strings.SplitN(existingIdentity, "|", 3)
			if len(parts) > 1 && parts[1] != string(item.Unit) {
				_ = rows.Close()
				return nil, false, domain.ErrPantryCodeUnitConflict
			}
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			_ = rows.Close()
			return nil, false, rowsErr
		}
		if closeErr := rows.Close(); closeErr != nil { return nil, false, closeErr }
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO pantry_items (
			id, name, category, quantity, unit, min_threshold, expiration_date,
			location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.Name, string(item.Category), item.Quantity, string(item.Unit),
		item.MinThreshold, item.ExpirationDate, string(item.Location), item.Barcode,
		item.Cost, item.UnitCost, item.SourceRecipeID, item.CreatedAt.Format(time.RFC3339),
		item.UpdatedAt.Format(time.RFC3339))
	if err != nil { return nil, false, err }
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO pantry_intake_keys (identity_key, pantry_item_id) VALUES (?, ?)
	`, identity, item.ID); err != nil {
		return nil, false, err
	}
	created, err := scanPantryItem(tx.QueryRowContext(ctx, `
		SELECT id, name, category, quantity, unit, min_threshold, expiration_date, location,
		       barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items WHERE id = ?
	`, item.ID))
	if err != nil { return nil, false, err }
	if err := tx.Commit(); err != nil { return nil, false, err }
	return created, true, nil
}

// --- PANTRY ITEMS ---

func (r *PantryRepository) CreatePantryItem(ctx context.Context, item *domain.PantryItem) error {
	if !item.UnitCostProvided && item.UnitCost <= 0 && item.Cost > 0 && item.Quantity > 0 {
		item.UnitCost = item.Cost / item.Quantity
	}
	if item.ID == "" {
		item.ID = "pantry_" + uuid.New().String()
	}
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now

	query := `
		INSERT INTO pantry_items (
			id, name, category, quantity, unit, min_threshold,
			expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	_, err := r.db.ExecContext(ctx, query,
		item.ID,
		item.Name,
		string(item.Category),
		item.Quantity,
		string(item.Unit),
		item.MinThreshold,
		item.ExpirationDate,
		string(item.Location),
		item.Barcode,
		item.Cost,
		item.UnitCost,
		item.SourceRecipeID,
		item.CreatedAt.Format(time.RFC3339),
		item.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil { return err }
	_, err = r.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO pantry_intake_keys (identity_key, pantry_item_id) VALUES (?, ?)
	`, pantryIntakeIdentity(item), item.ID)
	return err
}

func (r *PantryRepository) GetPantryItem(ctx context.Context, id string) (*domain.PantryItem, error) {
	query := `
		SELECT id, name, category, quantity, unit, min_threshold,
		       expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items
		WHERE id = ?
	`
	row := r.db.QueryRowContext(ctx, query, id)
	return scanPantryItem(row)
}

func (r *PantryRepository) GetPantryItemByName(ctx context.Context, name string) (*domain.PantryItem, error) {
	query := `
		SELECT id, name, category, quantity, unit, min_threshold,
		       expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items
		WHERE LOWER(TRIM(name)) = LOWER(TRIM(?))
		LIMIT 1
	`
	row := r.db.QueryRowContext(ctx, query, name)
	return scanPantryItem(row)
}

func (r *PantryRepository) UpdatePantryItem(ctx context.Context, item *domain.PantryItem) error {
	item.UpdatedAt = time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE pantry_items
		SET name = ?, category = ?, quantity = ?, unit = ?, min_threshold = ?,
		    expiration_date = ?, location = ?, barcode = ?, cost = ?, unit_cost = ?, source_recipe_id = ?, updated_at = ?
		WHERE id = ?
	`, item.Name, string(item.Category), item.Quantity, string(item.Unit), item.MinThreshold,
		item.ExpirationDate, string(item.Location), item.Barcode, item.Cost, item.UnitCost,
		item.SourceRecipeID, item.UpdatedAt.Format(time.RFC3339), item.ID)
	if err != nil { return err }
	n, _ := res.RowsAffected()
	if n == 0 { return domain.ErrItemNotFound }
	if item.Barcode != nil && strings.TrimSpace(*item.Barcode) != "" {
		prefix := "code:" + strings.ToLower(strings.TrimSpace(*item.Barcode)) + "|"
		rows, queryErr := tx.QueryContext(ctx, `
			SELECT identity_key, pantry_item_id FROM pantry_intake_keys
			WHERE substr(identity_key, 1, ?) = ?
		`, len([]rune(prefix)), prefix)
		if queryErr != nil { return queryErr }
		for rows.Next() {
			var existingIdentity, existingID string
			if scanErr := rows.Scan(&existingIdentity, &existingID); scanErr != nil {
				_ = rows.Close()
				return scanErr
			}
			if existingID == item.ID { continue }
			parts := strings.SplitN(existingIdentity, "|", 3)
			if len(parts) > 1 && parts[1] != string(item.Unit) {
				_ = rows.Close()
				return domain.ErrPantryCodeUnitConflict
			}
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			_ = rows.Close()
			return rowsErr
		}
		if closeErr := rows.Close(); closeErr != nil { return closeErr }
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pantry_intake_keys WHERE pantry_item_id = ?`, item.ID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO pantry_intake_keys (identity_key, pantry_item_id) VALUES (?, ?)
	`, pantryIntakeIdentity(item), item.ID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique constraint failed: pantry_intake_keys.identity_key") {
			return domain.ErrDuplicatePantryItem
		}
		return err
	}
	return tx.Commit()
}

func (r *PantryRepository) DeletePantryItem(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM pantry_intake_keys WHERE pantry_item_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM pantry_items WHERE id = ?`, id)
	if err != nil { return err }
	n, _ := res.RowsAffected()
	if n == 0 { return domain.ErrItemNotFound }
	return tx.Commit()
}

func (r *PantryRepository) ListPantryItems(ctx context.Context, category domain.Category, location domain.Location) ([]domain.PantryItem, error) {
	var sb strings.Builder
	sb.WriteString(`
		SELECT id, name, category, quantity, unit, min_threshold,
		       expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items
		WHERE 1=1
	`)
	var args []any

	if category != "" {
		sb.WriteString(" AND category = ?")
		args = append(args, string(category))
	}
	if location != "" {
		sb.WriteString(" AND location = ?")
		args = append(args, string(location))
	}

	sb.WriteString(" ORDER BY name ASC")

	rows, err := r.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.PantryItem
	for rows.Next() {
		item, err := scanPantryItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// ListPantryItemsPage applies filters and pagination in SQLite, before rows reach the application.
func (r *PantryRepository) ListPantryItemsPage(ctx context.Context, filter domain.PantryItemListFilter) ([]domain.PantryItem, int, error) {
	var where strings.Builder
	where.WriteString(" WHERE 1=1")
	var args []any

	if filter.Category != "" {
		where.WriteString(" AND category = ?")
		args = append(args, string(filter.Category))
	}
	if filter.Location != "" {
		where.WriteString(" AND location = ?")
		args = append(args, string(filter.Location))
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		where.WriteString(" AND (instr(lower(name), lower(?)) > 0 OR instr(COALESCE(barcode, ''), ?) > 0)")
		args = append(args, search, search)
	}

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pantry_items"+where.String(), args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	query := `
		SELECT id, name, category, quantity, unit, min_threshold,
		       expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items` + where.String() + " ORDER BY name ASC, id ASC LIMIT ? OFFSET ?"
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.db.QueryContext(ctx, query, pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]domain.PantryItem, 0, limit)
	for rows.Next() {
		item, scanErr := scanPantryItem(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *PantryRepository) ListExpiringPantryItems(ctx context.Context, days int) ([]domain.PantryItem, error) {
	deadline := time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02")
	query := `
		SELECT id, name, category, quantity, unit, min_threshold,
		       expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items
		WHERE expiration_date IS NOT NULL
		  AND expiration_date <= ?
		ORDER BY expiration_date ASC
	`
	rows, err := r.db.QueryContext(ctx, query, deadline)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.PantryItem
	for rows.Next() {
		item, err := scanPantryItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *PantryRepository) ListLowStockPantryItems(ctx context.Context) ([]domain.PantryItem, error) {
	query := `
		SELECT id, name, category, quantity, unit, min_threshold,
		       expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items
		WHERE quantity <= min_threshold
		ORDER BY quantity ASC
	`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.PantryItem
	for rows.Next() {
		item, err := scanPantryItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *PantryRepository) AdjustPantryQuantity(ctx context.Context, id string, delta float64) (*domain.PantryItem, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	query := `
		SELECT id, name, category, quantity, unit, min_threshold,
		       expiration_date, location, barcode, cost, unit_cost, source_recipe_id, created_at, updated_at
		FROM pantry_items
		WHERE id = ?
	`
	row := tx.QueryRowContext(ctx, query, id)
	item, err := scanPantryItem(row)
	if err != nil {
		return nil, err
	}

	newQty := math.Max(0, item.Quantity+delta)
	item.Quantity = math.Round(newQty*100) / 100
	item.UpdatedAt = time.Now().UTC()

	updateQuery := `UPDATE pantry_items SET quantity = ?, updated_at = ? WHERE id = ?`
	_, err = tx.ExecContext(ctx, updateQuery, item.Quantity, item.UpdatedAt.Format(time.RFC3339), item.ID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return item, nil
}

// --- RECIPES ---

func marshalRecipeList(values []string) (string, error) {
	if values == nil {
		values = []string{}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func marshalRecipeJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil { return "", err }
	return string(encoded), nil
}

func (r *PantryRepository) CreateRecipe(ctx context.Context, recipe *domain.Recipe) error {
	if recipe.ID == "" {
		recipe.ID = "recipe_" + uuid.New().String()
	}
	now := time.Now().UTC()
	if recipe.CreatedAt.IsZero() {
		recipe.CreatedAt = now
	}
	recipe.UpdatedAt = now


	appliancesJSON, err := marshalRecipeList(recipe.Appliances)
	if err != nil { return err }
	equipmentJSON, err := marshalRecipeList(recipe.Equipment)
	if err != nil { return err }
	allergensJSON, err := marshalRecipeList(recipe.Allergens)
	if err != nil { return err }
	tagsJSON, err := marshalRecipeList(recipe.Tags)
	if err != nil { return err }
	nutritionJSON, err := marshalRecipeJSON(recipe.Nutrition)
	if err != nil { return err }
	storageJSON, err := marshalRecipeJSON(recipe.Storage)
	if err != nil { return err }
	prepAheadJSON, err := marshalRecipeJSON(recipe.PrepAhead)
	if err != nil { return err }

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	query := `
		INSERT INTO recipes (
			id, title, description, category, portions_base,
			prep_time_minutes, cook_time_minutes, instructions, image_url,
			appliances_json, equipment_json, allergens_json, nutrition_json, storage_json, tags_json,
			prep_ahead_json, personal_notes, family_rating, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	_, err = tx.ExecContext(ctx, query,
		recipe.ID,
		recipe.Title,
		recipe.Description,
		string(recipe.Category),
		recipe.PortionsBase,
		recipe.PrepTimeMinutes,
		recipe.CookTimeMinutes,
		recipe.Instructions,
		recipe.ImageURL,
		appliancesJSON,
		equipmentJSON,
		allergensJSON,
		nutritionJSON,
		storageJSON,
		tagsJSON,
		prepAheadJSON,
		recipe.PersonalNotes,
		recipe.FamilyRating,
		recipe.CreatedAt.Format(time.RFC3339),
		recipe.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate_recipe_title") {
			return domain.ErrDuplicateRecipeTitle
		}
		return err
	}

	for position, ing := range recipe.Ingredients {
		if ing.ID == "" {
			ing.ID = "ing_" + uuid.New().String()
		}
		ingQuery := `
			INSERT INTO recipe_ingredients (
				id, recipe_id, pantry_item_id, name, quantity, unit, is_optional, allergens_json, substitutions_json, position
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`
		opt := 0
		if ing.IsOptional { opt = 1 }
		ingredientAllergensJSON, err := marshalRecipeList(ing.Allergens)
		if err != nil { return err }
		substitutionsJSON, err := marshalRecipeJSON(ing.Substitutions)
		if err != nil { return err }
		_, err = tx.ExecContext(ctx, ingQuery,
			ing.ID,
			recipe.ID,
			ing.PantryItemID,
			ing.Name,
			ing.Quantity,
			string(ing.Unit),
			opt,
			ingredientAllergensJSON,
			substitutionsJSON,
			position,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (r *PantryRepository) GetRecipe(ctx context.Context, id string) (*domain.Recipe, error) {
	query := `
		SELECT id, title, description, category, portions_base,
		       prep_time_minutes, cook_time_minutes, instructions, image_url,
		       appliances_json, equipment_json, allergens_json, nutrition_json, storage_json,
		       tags_json, prep_ahead_json, personal_notes, family_rating, created_at, updated_at
		FROM recipes
		WHERE id = ?
	`
	row := r.db.QueryRowContext(ctx, query, id)
	recipe, err := scanRecipe(row)
	if err != nil {
		return nil, err
	}

	ingredients, err := r.loadRecipeIngredients(ctx, recipe.ID)
	if err != nil {
		return nil, err
	}
	recipe.Ingredients = ingredients
	return recipe, nil
}

func (r *PantryRepository) UpdateRecipe(ctx context.Context, recipe *domain.Recipe) error {
	recipe.UpdatedAt = time.Now().UTC()


	appliancesJSON, err := marshalRecipeList(recipe.Appliances)
	if err != nil { return err }
	equipmentJSON, err := marshalRecipeList(recipe.Equipment)
	if err != nil { return err }
	allergensJSON, err := marshalRecipeList(recipe.Allergens)
	if err != nil { return err }
	tagsJSON, err := marshalRecipeList(recipe.Tags)
	if err != nil { return err }
	nutritionJSON, err := marshalRecipeJSON(recipe.Nutrition)
	if err != nil { return err }
	storageJSON, err := marshalRecipeJSON(recipe.Storage)
	if err != nil { return err }
	prepAheadJSON, err := marshalRecipeJSON(recipe.PrepAhead)
	if err != nil { return err }

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	query := `
		UPDATE recipes
		SET title = ?, description = ?, category = ?, portions_base = ?,
		    prep_time_minutes = ?, cook_time_minutes = ?, instructions = ?,
		    image_url = ?, appliances_json = ?, equipment_json = ?, allergens_json = ?,
		    nutrition_json = ?, storage_json = ?, tags_json = ?, prep_ahead_json = ?,
		    personal_notes = ?, family_rating = ?, updated_at = ?
		WHERE id = ?
	`
	res, err := tx.ExecContext(ctx, query,
		recipe.Title,
		recipe.Description,
		string(recipe.Category),
		recipe.PortionsBase,
		recipe.PrepTimeMinutes,
		recipe.CookTimeMinutes,
		recipe.Instructions,
		recipe.ImageURL,
		appliancesJSON,
		equipmentJSON,
		allergensJSON,
		nutritionJSON,
		storageJSON,
		tagsJSON,
		prepAheadJSON,
		recipe.PersonalNotes,
		recipe.FamilyRating,
		recipe.UpdatedAt.Format(time.RFC3339),
		recipe.ID,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate_recipe_title") {
			return domain.ErrDuplicateRecipeTitle
		}
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrRecipeNotFound
	}

	// Replace ingredients
	if _, err := tx.ExecContext(ctx, "DELETE FROM recipe_ingredients WHERE recipe_id = ?", recipe.ID); err != nil {
		return err
	}

	for position, ing := range recipe.Ingredients {
		if ing.ID == "" {
			ing.ID = "ing_" + uuid.New().String()
		}
		opt := 0
		if ing.IsOptional { opt = 1 }
		ingredientAllergensJSON, err := marshalRecipeList(ing.Allergens)
		if err != nil { return err }
		substitutionsJSON, err := marshalRecipeJSON(ing.Substitutions)
		if err != nil { return err }
		ingQuery := `
			INSERT INTO recipe_ingredients (
				id, recipe_id, pantry_item_id, name, quantity, unit, is_optional, allergens_json, substitutions_json, position
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`
		_, err = tx.ExecContext(ctx, ingQuery,
			ing.ID,
			recipe.ID,
			ing.PantryItemID,
			ing.Name,
			ing.Quantity,
			string(ing.Unit),
			opt,
			ingredientAllergensJSON,
			substitutionsJSON,
			position,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (r *PantryRepository) DeleteRecipe(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM recipes WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrRecipeNotFound
	}
	return nil
}

func (r *PantryRepository) ListRecipes(ctx context.Context, category domain.RecipeCategory) ([]domain.Recipe, error) {
	var sb strings.Builder
	sb.WriteString(`
		SELECT id, title, description, category, portions_base,
		       prep_time_minutes, cook_time_minutes, instructions, image_url,
		       appliances_json, equipment_json, allergens_json, nutrition_json, storage_json,
		       tags_json, prep_ahead_json, personal_notes, family_rating, created_at, updated_at
		FROM recipes
		WHERE 1=1
	`)
	var args []any
	if category != "" {
		sb.WriteString(" AND category = ?")
		args = append(args, string(category))
	}
	sb.WriteString(" ORDER BY title ASC")

	rows, err := r.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var recipes []domain.Recipe
	for rows.Next() {
		rec, err := scanRecipe(rows)
		if err != nil {
			return nil, err
		}
		recipes = append(recipes, *rec)
	}

	// Load ingredients for each recipe
	for i := range recipes {
		ing, err := r.loadRecipeIngredients(ctx, recipes[i].ID)
		if err == nil {
			recipes[i].Ingredients = ing
		}
	}

	return recipes, rows.Err()
}

// ListRecipesPage returns only one bounded page of recipes and loads ingredients
// only for those rows. COUNT is evaluated using the same filters as the page query.
func (r *PantryRepository) ListRecipesPage(ctx context.Context, filter domain.RecipeListFilter) ([]domain.Recipe, int, error) {
	var where strings.Builder
	where.WriteString(" WHERE 1=1")
	var args []any

	if filter.Category != "" {
		where.WriteString(" AND recipes.category = ?")
		args = append(args, string(filter.Category))
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		where.WriteString(` AND (
			instr(lower(recipes.title), lower(?)) > 0
			OR instr(lower(COALESCE(recipes.description, '')), lower(?)) > 0
			OR instr(lower(COALESCE(recipes.instructions, '')), lower(?)) > 0
			OR instr(lower(COALESCE(recipes.tags_json, '[]')), lower(?)) > 0
			OR EXISTS (
				SELECT 1 FROM recipe_ingredients ri
				WHERE ri.recipe_id = recipes.id AND instr(lower(ri.name), lower(?)) > 0
			)
		)`)
		args = append(args, search, search, search, search, search)
	}
	if filter.OnlyCookable {
		where.WriteString(` AND NOT EXISTS (
			SELECT 1
			FROM recipe_ingredients ri
			LEFT JOIN pantry_items pi
			  ON pi.id = ri.pantry_item_id
			  OR (
			    lower(pi.name) = lower(ri.name)
			    AND NOT EXISTS (SELECT 1 FROM pantry_items by_id WHERE by_id.id = ri.pantry_item_id)
			  )
			WHERE ri.recipe_id = recipes.id
			  AND ri.is_optional = 0
			  AND (pi.id IS NULL OR pi.quantity < ri.quantity)
		)`)
	}
	if filter.FilterIDs {
		if len(filter.IDs) == 0 {
			return []domain.Recipe{}, 0, nil
		}
		placeholders := make([]string, len(filter.IDs))
		for i, id := range filter.IDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where.WriteString(" AND recipes.id IN (" + strings.Join(placeholders, ",") + ")")
	}
	for _, allergen := range filter.ExcludeAllergens {
		allergen = strings.TrimSpace(allergen)
		if allergen == "" {
			continue
		}
		// JSON arrays contain quoted values; match the complete allergen token
		// rather than accidentally excluding e.g. "peanut" for "nut".
		needle := "\"" + strings.ToLower(allergen) + "\""
		where.WriteString(` AND NOT (
			instr(lower(COALESCE(recipes.allergens_json, '[]')), ?) > 0
			OR EXISTS (
				SELECT 1 FROM recipe_ingredients ri
				WHERE ri.recipe_id = recipes.id
				  AND instr(lower(COALESCE(ri.allergens_json, '[]')), ?) > 0
			)
		)`)
		args = append(args, needle, needle)
	}

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM recipes"+where.String(), args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	query := `
		SELECT id, title, description, category, portions_base,
		       prep_time_minutes, cook_time_minutes, instructions, image_url,
		       appliances_json, equipment_json, allergens_json, nutrition_json, storage_json,
		       tags_json, prep_ahead_json, personal_notes, family_rating, created_at, updated_at
		FROM recipes` + where.String() + " ORDER BY title COLLATE NOCASE ASC, id ASC LIMIT ? OFFSET ?"
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.db.QueryContext(ctx, query, pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	recipes := make([]domain.Recipe, 0, limit)
	for rows.Next() {
		rec, scanErr := scanRecipe(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		recipes = append(recipes, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	for i := range recipes {
		ingredients, loadErr := r.loadRecipeIngredients(ctx, recipes[i].ID)
		if loadErr != nil {
			return nil, 0, loadErr
		}
		recipes[i].Ingredients = ingredients
	}
	return recipes, total, nil
}

func (r *PantryRepository) loadRecipeIngredients(ctx context.Context, recipeID string) ([]domain.RecipeIngredient, error) {
	query := `
		SELECT id, recipe_id, pantry_item_id, name, quantity, unit, is_optional, allergens_json, substitutions_json
		FROM recipe_ingredients
		WHERE recipe_id = ?
		ORDER BY position ASC, id ASC
	`
	rows, err := r.db.QueryContext(ctx, query, recipeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []domain.RecipeIngredient
	for rows.Next() {
		var ing domain.RecipeIngredient
		var optInt int
		var unitStr, allergensJSON, substitutionsJSON string
		err := rows.Scan(
			&ing.ID,
			&ing.RecipeID,
			&ing.PantryItemID,
			&ing.Name,
			&ing.Quantity,
			&unitStr,
			&optInt,
			&allergensJSON,
			&substitutionsJSON,
		)
		if err != nil {
			return nil, err
		}
		ing.Unit = domain.Unit(unitStr)
		ing.IsOptional = optInt == 1
		if allergensJSON != "" { if err := json.Unmarshal([]byte(allergensJSON), &ing.Allergens); err != nil { return nil, err } }
		if substitutionsJSON != "" { if err := json.Unmarshal([]byte(substitutionsJSON), &ing.Substitutions); err != nil { return nil, err } }
		list = append(list, ing)
	}
	return list, rows.Err()
}

// --- MEAL PLANS ---

func (r *PantryRepository) CreateMealPlan(ctx context.Context, plan *domain.MealPlan) error {
	if plan.ID == "" {
		plan.ID = "meal_" + uuid.New().String()
	}
	now := time.Now().UTC()
	if plan.CreatedAt.IsZero() {
		plan.CreatedAt = now
	}
	plan.UpdatedAt = now

	query := `
		INSERT INTO meal_plans (
			id, plan_date, meal_type, recipe_id, custom_title,
			persons_count, notes, status, consumed_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	var consumedAtStr *string
	if plan.ConsumedAt != nil {
		s := plan.ConsumedAt.Format(time.RFC3339)
		consumedAtStr = &s
	}

	_, err := r.db.ExecContext(ctx, query,
		plan.ID,
		plan.PlanDate,
		string(plan.MealType),
		plan.RecipeID,
		plan.CustomTitle,
		plan.PersonsCount,
		plan.Notes,
		string(plan.Status),
		consumedAtStr,
		plan.CreatedAt.Format(time.RFC3339),
		plan.UpdatedAt.Format(time.RFC3339),
	)
	return err
}

func (r *PantryRepository) GetMealPlan(ctx context.Context, id string) (*domain.MealPlan, error) {
	query := `
		SELECT id, plan_date, meal_type, recipe_id, custom_title,
		       persons_count, notes, status, consumed_at, created_at, updated_at
		FROM meal_plans
		WHERE id = ?
	`
	row := r.db.QueryRowContext(ctx, query, id)
	return scanMealPlan(row)
}

func (r *PantryRepository) UpdateMealPlan(ctx context.Context, plan *domain.MealPlan) error {
	plan.UpdatedAt = time.Now().UTC()
	var consumedAtStr *string
	if plan.ConsumedAt != nil {
		s := plan.ConsumedAt.Format(time.RFC3339)
		consumedAtStr = &s
	}

	query := `
		UPDATE meal_plans
		SET plan_date = ?, meal_type = ?, recipe_id = ?, custom_title = ?,
		    persons_count = ?, notes = ?, status = ?, consumed_at = ?, updated_at = ?
		WHERE id = ?
	`
	res, err := r.db.ExecContext(ctx, query,
		plan.PlanDate,
		string(plan.MealType),
		plan.RecipeID,
		plan.CustomTitle,
		plan.PersonsCount,
		plan.Notes,
		string(plan.Status),
		consumedAtStr,
		plan.UpdatedAt.Format(time.RFC3339),
		plan.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrMealPlanNotFound
	}
	return nil
}

func (r *PantryRepository) DeleteMealPlan(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM meal_plans WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrMealPlanNotFound
	}
	return nil
}

func (r *PantryRepository) ListMealPlans(ctx context.Context, startDate, endDate string) ([]domain.MealPlan, error) {
	var sb strings.Builder
	sb.WriteString(`
		SELECT id, plan_date, meal_type, recipe_id, custom_title,
		       persons_count, notes, status, consumed_at, created_at, updated_at
		FROM meal_plans
		WHERE 1=1
	`)
	var args []any
	if startDate != "" {
		sb.WriteString(" AND plan_date >= ?")
		args = append(args, startDate)
	}
	if endDate != "" {
		sb.WriteString(" AND plan_date <= ?")
		args = append(args, endDate)
	}
	sb.WriteString(" ORDER BY plan_date ASC, meal_type ASC")

	rows, err := r.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []domain.MealPlan
	for rows.Next() {
		plan, err := scanMealPlan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *plan)
	}

	// Populate recipe objects if referenced
	for i := range list {
		if list[i].RecipeID != nil && *list[i].RecipeID != "" {
			if rec, err := r.GetRecipe(ctx, *list[i].RecipeID); err == nil {
				list[i].Recipe = rec
			}
		}
	}

	return list, rows.Err()
}

func (r *PantryRepository) MarkMealPlanConsumed(ctx context.Context, id string, consumedAt time.Time) error {
	query := `
		UPDATE meal_plans
		SET status = 'consumed', consumed_at = ?, updated_at = ?
		WHERE id = ?
	`
	nowStr := consumedAt.Format(time.RFC3339)
	res, err := r.db.ExecContext(ctx, query, nowStr, nowStr, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrMealPlanNotFound
	}
	return nil
}

// --- SCAN HELPERS ---

func scanPantryItem(s scannable) (*domain.PantryItem, error) {
	var item domain.PantryItem
	var catStr, unitStr, locStr string
	var createdAtStr, updatedAtStr string

	err := s.Scan(
		&item.ID,
		&item.Name,
		&catStr,
		&item.Quantity,
		&unitStr,
		&item.MinThreshold,
		&item.ExpirationDate,
		&locStr,
		&item.Barcode,
		&item.Cost,
		&item.UnitCost,
		&item.SourceRecipeID,
		&createdAtStr,
		&updatedAtStr,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, domain.ErrItemNotFound
		}
		return nil, err
	}

	item.Category = domain.Category(catStr)
	item.Unit = domain.Unit(unitStr)
	item.Location = domain.Location(locStr)
	item.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr)
	item.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAtStr)
	return &item, nil
}

func scanRecipe(s scannable) (*domain.Recipe, error) {
	var rec domain.Recipe
	var catStr, appliancesJSON, equipmentJSON, allergensJSON, nutritionJSON, storageJSON, tagsJSON, prepAheadJSON, createdAtStr, updatedAtStr string

	err := s.Scan(
		&rec.ID,
		&rec.Title,
		&rec.Description,
		&catStr,
		&rec.PortionsBase,
		&rec.PrepTimeMinutes,
		&rec.CookTimeMinutes,
		&rec.Instructions,
		&rec.ImageURL,
		&appliancesJSON,
		&equipmentJSON,
		&allergensJSON,
		&nutritionJSON,
		&storageJSON,
		&tagsJSON,
		&prepAheadJSON,
		&rec.PersonalNotes,
		&rec.FamilyRating,
		&createdAtStr,
		&updatedAtStr,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, domain.ErrRecipeNotFound
		}
		return nil, err
	}

	rec.Category = domain.RecipeCategory(catStr)
	if appliancesJSON != "" {
		if err := json.Unmarshal([]byte(appliancesJSON), &rec.Appliances); err != nil { return nil, err }
	}
	if equipmentJSON != "" { if err := json.Unmarshal([]byte(equipmentJSON), &rec.Equipment); err != nil { return nil, err } }
	if allergensJSON != "" { if err := json.Unmarshal([]byte(allergensJSON), &rec.Allergens); err != nil { return nil, err } }
	if nutritionJSON != "" && nutritionJSON != "null" { var value domain.RecipeNutrition; if err := json.Unmarshal([]byte(nutritionJSON), &value); err != nil { return nil, err }; rec.Nutrition = &value }
	if storageJSON != "" && storageJSON != "null" { var value domain.RecipeStorage; if err := json.Unmarshal([]byte(storageJSON), &value); err != nil { return nil, err }; rec.Storage = &value }
	if tagsJSON != "" { if err := json.Unmarshal([]byte(tagsJSON), &rec.Tags); err != nil { return nil, err } }
	if prepAheadJSON != "" { if err := json.Unmarshal([]byte(prepAheadJSON), &rec.PrepAhead); err != nil { return nil, err } }
	rec.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr)
	rec.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAtStr)
	return &rec, nil
}

func scanMealPlan(s scannable) (*domain.MealPlan, error) {
	var plan domain.MealPlan
	var typeStr, statusStr string
	var consumedAtStr *string
	var createdAtStr, updatedAtStr string

	err := s.Scan(
		&plan.ID,
		&plan.PlanDate,
		&typeStr,
		&plan.RecipeID,
		&plan.CustomTitle,
		&plan.PersonsCount,
		&plan.Notes,
		&statusStr,
		&consumedAtStr,
		&createdAtStr,
		&updatedAtStr,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, domain.ErrMealPlanNotFound
		}
		return nil, err
	}

	plan.MealType = domain.MealType(typeStr)
	plan.Status = domain.MealStatus(statusStr)
	plan.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr)
	plan.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAtStr)
	if consumedAtStr != nil && *consumedAtStr != "" {
		t, err := time.Parse(time.RFC3339, *consumedAtStr)
		if err == nil {
			plan.ConsumedAt = &t
		}
	}
	return &plan, nil
}
