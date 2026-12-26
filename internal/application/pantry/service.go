package pantry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	domainFinance "github.com/domus-hub/domus/internal/domain/finance"
	domain "github.com/domus-hub/domus/internal/domain/pantry"
	"github.com/google/uuid"
)

// FinanceRecorder abstracts recording expenses into the Home Finance module.
type FinanceRecorder interface {
	RecordExpense(ctx context.Context, title string, amount float64, cat domainFinance.Category, subcat domainFinance.Subcategory, date time.Time, isFixed bool, notes string) (*domainFinance.Expense, error)
}

// ShoppingListAdder abstracts adding items into the household shopping list.
type ShoppingListAdder interface {
	AddItem(ctx context.Context, title string, quantity string, category string, addedBy string) error
}

// FinanceExpenseUpdater updates the Home Finance movement linked to a saved receipt.
type FinanceExpenseUpdater interface {
	GetExpenseByID(ctx context.Context, id string) (*domainFinance.Expense, error)
	UpdateExpense(ctx context.Context, expense *domainFinance.Expense) error
}

// FinanceExpenseDeleter compensates a newly recorded expense if receipt persistence fails.
type FinanceExpenseDeleter interface {
	DeleteExpense(ctx context.Context, id string) error
}

// Service coordinates pantry inventory, recipes, meal planning, and receipt imports.
var (
	// ErrInvalidReceiptImport identifies user-supplied receipt data that cannot
	// be safely imported.
	ErrInvalidReceiptImport = errors.New("pantry: invalid receipt import")
	// ErrReceiptInventoryConflict indicates that an item cannot be merged into
	// the existing pantry inventory without changing its measurement unit.
	ErrReceiptInventoryConflict = errors.New("pantry: receipt item conflicts with pantry inventory")
	// ErrReceiptFinanceUnavailable is returned instead of silently skipping an
	// expense when the user explicitly requested financial registration.
	ErrReceiptFinanceUnavailable = errors.New("pantry: finance integration is unavailable")
	ErrReceiptHistoryUnavailable = errors.New("pantry: receipt history storage is unavailable")
)

type Service struct {
	repo          domain.Repository
	bus           events.Bus
	ocrParser     *ReceiptParser
	financeApp    FinanceRecorder
	shoppingApp   ShoppingListAdder
	logger        *slog.Logger
	recipeTitleMu sync.Mutex
}

// NewService instantiates the pantry application service.
func NewService(
	repo domain.Repository,
	bus events.Bus,
	financeApp FinanceRecorder,
	shoppingApp ShoppingListAdder,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		repo:        repo,
		bus:         bus,
		ocrParser:   NewReceiptParser(),
		financeApp:  financeApp,
		shoppingApp: shoppingApp,
		logger:      logger,
	}
}

// --- PANTRY ITEMS ---

type CreatePantryItemRequest struct {
	Name           string          `json:"name"`
	Category       domain.Category `json:"category"`
	Quantity       float64         `json:"quantity"`
	Unit           domain.Unit     `json:"unit"`
	MinThreshold   float64         `json:"min_threshold"`
	ExpirationDate *string         `json:"expiration_date,omitempty"`
	Location       domain.Location `json:"location"`
	Barcode        *string         `json:"barcode,omitempty"`
	Cost           float64         `json:"cost"`
	UnitCost       *float64        `json:"unit_cost,omitempty"`
	SourceRecipeID *string         `json:"source_recipe_id,omitempty"`
}

func (s *Service) CreatePantryItem(ctx context.Context, req CreatePantryItemRequest) (*domain.PantryItem, error) {
	now := time.Now().UTC()
	item := &domain.PantryItem{
		ID:             uuid.NewString(),
		Name:           req.Name,
		Category:       req.Category,
		Quantity:       req.Quantity,
		Unit:           req.Unit,
		MinThreshold:   req.MinThreshold,
		ExpirationDate: req.ExpirationDate,
		Location:       req.Location,
		Barcode:        req.Barcode,
		Cost:           req.Cost,
		SourceRecipeID: req.SourceRecipeID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if req.UnitCost != nil {
		item.UnitCost = *req.UnitCost
		item.UnitCostProvided = true
	}
	if req.UnitCost == nil && item.UnitCost <= 0 && item.Cost > 0 && item.Quantity > 0 {
		item.UnitCost = item.Cost / item.Quantity
	}

	if err := item.Validate(); err != nil {
		return nil, err
	}

	if err := s.repo.CreatePantryItem(ctx, item); err != nil {
		return nil, fmt.Errorf("pantry: failed to create item: %w", err)
	}
	// This flag only distinguishes omitted from explicitly supplied zero on insert.
	item.UnitCostProvided = false

	if item.IsLowStock() {
		s.publishLowStockEvent(item)
	}

	return item, nil
}

// IntakePantryItem creates or increments stock using either a scanned identifier
// (barcode/QR/NDEF token) or a canonical natural identity. Batch/expiry/location
// distinctions are preserved so separate lots are not accidentally collapsed.
func (s *Service) IntakePantryItem(ctx context.Context, req CreatePantryItemRequest) (*domain.PantryItem, bool, error) {
	if req.Barcode != nil {
		normalized := strings.ToUpper(strings.TrimSpace(*req.Barcode))
		if normalized == "" || len(normalized) > 512 {
			return nil, false, domain.ErrInvalidBarcode
		}
		if req.Quantity <= 0 {
			return nil, false, domain.ErrInvalidQuantity
		}
		req.Barcode = &normalized
	}

	now := time.Now().UTC()
	item := &domain.PantryItem{
		ID:             uuid.NewString(),
		Name:           req.Name,
		Category:       req.Category,
		Quantity:       req.Quantity,
		Unit:           req.Unit,
		MinThreshold:   req.MinThreshold,
		ExpirationDate: req.ExpirationDate,
		Location:       req.Location,
		Barcode:        req.Barcode,
		Cost:           req.Cost,
		SourceRecipeID: req.SourceRecipeID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if req.UnitCost != nil {
		item.UnitCost = *req.UnitCost
		item.UnitCostProvided = true
	} else if item.Cost > 0 && item.Quantity > 0 {
		item.UnitCost = item.Cost / item.Quantity
	}
	if err := item.Validate(); err != nil {
		return nil, false, err
	}
	repository, ok := s.repo.(domain.PantryStockIntakeRepository)
	if !ok {
		return nil, false, fmt.Errorf("pantry: repository does not support atomic stock intake")
	}
	saved, created, err := repository.IntakePantryItem(ctx, item)
	if err != nil {
		return nil, false, err
	}
	if saved.IsLowStock() {
		s.publishLowStockEvent(saved)
	}
	return saved, created, nil
}

func (s *Service) GetPantryItem(ctx context.Context, id string) (*domain.PantryItem, error) {
	return s.repo.GetPantryItem(ctx, id)
}

func (s *Service) UpdatePantryItem(ctx context.Context, id string, req CreatePantryItemRequest) (*domain.PantryItem, error) {
	existing, err := s.repo.GetPantryItem(ctx, id)
	if err != nil {
		return nil, err
	}

	existing.Name = req.Name
	existing.Category = req.Category
	existing.Quantity = req.Quantity
	existing.Unit = req.Unit
	existing.MinThreshold = req.MinThreshold
	existing.ExpirationDate = req.ExpirationDate
	existing.Location = req.Location
	existing.Barcode = req.Barcode
	existing.Cost = req.Cost
	if req.SourceRecipeID != nil {
		existing.SourceRecipeID = req.SourceRecipeID
	}
	if req.UnitCost != nil {
		existing.UnitCost = *req.UnitCost
	} else if existing.UnitCost <= 0 && existing.Cost > 0 && existing.Quantity > 0 {
		existing.UnitCost = existing.Cost / existing.Quantity
	}
	existing.UpdatedAt = time.Now().UTC()

	if err := existing.Validate(); err != nil {
		return nil, err
	}

	if err := s.repo.UpdatePantryItem(ctx, existing); err != nil {
		return nil, fmt.Errorf("pantry: failed to update item: %w", err)
	}

	if existing.IsLowStock() {
		s.publishLowStockEvent(existing)
	}

	return existing, nil
}

func (s *Service) DeletePantryItem(ctx context.Context, id string) error {
	return s.repo.DeletePantryItem(ctx, id)
}

func (s *Service) ListPantryItems(ctx context.Context, category domain.Category, location domain.Location) ([]domain.PantryItem, error) {
	return s.repo.ListPantryItems(ctx, category, location)
}

// ListPantryItemsPage returns a filtered, bounded inventory page and its full match count.
func (s *Service) ListPantryItemsPage(ctx context.Context, filter domain.PantryItemListFilter) ([]domain.PantryItem, int, error) {
	if repo, ok := s.repo.(domain.PagedPantryItemRepository); ok {
		return repo.ListPantryItemsPage(ctx, filter)
	}

	items, err := s.repo.ListPantryItems(ctx, filter.Category, filter.Location)
	if err != nil {
		return nil, 0, err
	}
	if search := strings.ToLower(strings.TrimSpace(filter.Search)); search != "" {
		filtered := items[:0]
		for _, item := range items {
			barcode := ""
			if item.Barcode != nil {
				barcode = *item.Barcode
			}
			if strings.Contains(strings.ToLower(item.Name), search) || strings.Contains(strings.ToLower(barcode), search) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	total := len(items)
	start := filter.Offset
	if start < 0 { start = 0 }
	if start > total { start = total }
	end := start + filter.Limit
	if filter.Limit <= 0 { end = start + 25 }
	if end > total { end = total }
	return items[start:end], total, nil
}

func (s *Service) ListExpiringItems(ctx context.Context, days int) ([]domain.PantryItem, error) {
	if days <= 0 {
		days = 3
	}
	return s.repo.ListExpiringPantryItems(ctx, days)
}

func (s *Service) ListLowStockItems(ctx context.Context) ([]domain.PantryItem, error) {
	return s.repo.ListLowStockPantryItems(ctx)
}

func (s *Service) AdjustQuantity(ctx context.Context, id string, delta float64) (*domain.PantryItem, error) {
	item, err := s.repo.AdjustPantryQuantity(ctx, id, delta)
	if err != nil {
		return nil, err
	}
	if item.IsLowStock() {
		s.publishLowStockEvent(item)
	}
	return item, nil
}

// --- RECIPES ---

type RecipeIngredientRequest struct {
	PantryItemID  *string                                `json:"pantry_item_id,omitempty"`
	Name          string                                 `json:"name"`
	Quantity      float64                                `json:"quantity"`
	Unit          domain.Unit                            `json:"unit"`
	IsOptional    bool                                   `json:"is_optional"`
	Allergens     []string                               `json:"allergens,omitempty"`
	Substitutions []domain.RecipeIngredientSubstitution `json:"substitutions,omitempty"`
}

type CreateRecipeRequest struct {
	Title           string                    `json:"title"`
	Description     string                    `json:"description,omitempty"`
	Category        domain.RecipeCategory     `json:"category"`
	PortionsBase    int                       `json:"portions_base"`
	PrepTimeMinutes int                       `json:"prep_time_minutes"`
	CookTimeMinutes int                       `json:"cook_time_minutes"`
	Instructions    string                    `json:"instructions"`
	ImageURL        *string                   `json:"image_url,omitempty"`
	Appliances      []string                  `json:"appliances,omitempty"`
	Equipment       []string                  `json:"equipment,omitempty"`
	Ingredients     []RecipeIngredientRequest `json:"ingredients"`
	Allergens       []string                  `json:"allergens,omitempty"`
	Nutrition       *domain.RecipeNutrition   `json:"nutrition,omitempty"`
	Storage         *domain.RecipeStorage     `json:"storage,omitempty"`
	Tags            []string                  `json:"tags,omitempty"`
	PrepAhead       []domain.RecipePrepTask   `json:"prep_ahead,omitempty"`
	PersonalNotes   string                    `json:"personal_notes,omitempty"`
	FamilyRating    float64                   `json:"family_rating,omitempty"`
}

// normalizeRecipeIngredients combines repeated lines for the same product, unit,
// optionality and pantry mapping. Quantities are summed before persistence, so
// imported recipes cannot silently contain duplicate ingredient rows.
func normalizeRecipeIngredients(entries []RecipeIngredientRequest) ([]RecipeIngredientRequest, error) {
	out := make([]RecipeIngredientRequest, 0, len(entries))
	indexByKey := make(map[string]int, len(entries))
	for _, entry := range entries {
		entry.Name = strings.Join(strings.Fields(strings.TrimSpace(entry.Name)), " ")
		pantryID := ""
		if entry.PantryItemID != nil { pantryID = strings.TrimSpace(*entry.PantryItemID) }
		key := strings.ToLower(entry.Name) + "|" + string(entry.Unit) + "|" + strconv.FormatBool(entry.IsOptional) + "|" + pantryID
		if index, exists := indexByKey[key]; exists {
			merged := &out[index]
			merged.Quantity += entry.Quantity
			if merged.Quantity > 1000000 { return nil, domain.ErrInvalidRecipeMetadata }
			merged.Allergens = mergeUniqueRecipeStrings(merged.Allergens, entry.Allergens)
			merged.Substitutions = mergeRecipeSubstitutions(merged.Substitutions, entry.Substitutions)
			continue
		}
		entry.Allergens = mergeUniqueRecipeStrings(nil, entry.Allergens)
		entry.Substitutions = mergeRecipeSubstitutions(nil, entry.Substitutions)
		indexByKey[key] = len(out)
		out = append(out, entry)
	}
	return out, nil
}

func mergeUniqueRecipeStrings(current, incoming []string) []string {
	seen := make(map[string]struct{}, len(current)+len(incoming))
	out := make([]string, 0, len(current)+len(incoming))
	for _, value := range append(append([]string(nil), current...), incoming...) {
		normalized := strings.TrimSpace(value)
		key := strings.ToLower(normalized)
		if normalized == "" { continue }
		if _, exists := seen[key]; exists { continue }
		seen[key] = struct{}{}
		out = append(out, normalized)
	}
	return out
}

func mergeRecipeSubstitutions(current, incoming []domain.RecipeIngredientSubstitution) []domain.RecipeIngredientSubstitution {
	out := append([]domain.RecipeIngredientSubstitution(nil), current...)
	seen := make(map[string]struct{}, len(out)+len(incoming))
	for _, item := range out {
		key := strings.ToLower(strings.TrimSpace(item.Name)) + "|" + string(item.Unit) + "|" + strconv.FormatFloat(item.Quantity, 'g', -1, 64) + "|" + strings.TrimSpace(item.Note)
		seen[key] = struct{}{}
	}
	for _, item := range incoming {
		key := strings.ToLower(strings.TrimSpace(item.Name)) + "|" + string(item.Unit) + "|" + strconv.FormatFloat(item.Quantity, 'g', -1, 64) + "|" + strings.TrimSpace(item.Note)
		if _, exists := seen[key]; exists { continue }
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}

func normalizeRecipeTitle(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), " "))
}

func (s *Service) ensureUniqueRecipeTitle(ctx context.Context, title, excludingID string) error {
	recipes, err := s.repo.ListRecipes(ctx, "")
	if err != nil {
		return fmt.Errorf("pantry: check recipe title uniqueness: %w", err)
	}
	normalized := normalizeRecipeTitle(title)
	for _, recipe := range recipes {
		if recipe.ID != excludingID && normalizeRecipeTitle(recipe.Title) == normalized {
			return domain.ErrDuplicateRecipeTitle
		}
	}
	return nil
}

func (s *Service) CreateRecipe(ctx context.Context, req CreateRecipeRequest) (*domain.Recipe, error) {
	now := time.Now().UTC()
	recipeID := uuid.NewString()
	normalizedIngredients, err := normalizeRecipeIngredients(req.Ingredients)
	if err != nil { return nil, err }

	ingredients := make([]domain.RecipeIngredient, len(normalizedIngredients))
	for i, ing := range normalizedIngredients {
		ingredients[i] = domain.RecipeIngredient{
			ID:           uuid.NewString(),
			RecipeID:     recipeID,
			PantryItemID: ing.PantryItemID,
			Name:         ing.Name,
			Quantity:     ing.Quantity,
			Unit:         ing.Unit,
			IsOptional:    ing.IsOptional,
			Allergens:     ing.Allergens,
			Substitutions: ing.Substitutions,
		}
	}

	recipe := &domain.Recipe{
		ID:              recipeID,
		Title:           req.Title,
		Description:     req.Description,
		Category:        req.Category,
		PortionsBase:    req.PortionsBase,
		PrepTimeMinutes: req.PrepTimeMinutes,
		CookTimeMinutes: req.CookTimeMinutes,
		Instructions:    req.Instructions,
		ImageURL:        req.ImageURL,
		Appliances:      req.Appliances,
		Equipment:       req.Equipment,
		Allergens:       req.Allergens,
		Nutrition:       req.Nutrition,
		Storage:         req.Storage,
		Tags:            req.Tags,
		PrepAhead:       req.PrepAhead,
		PersonalNotes:   req.PersonalNotes,
		FamilyRating:    req.FamilyRating,
		Ingredients:     ingredients,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	if err := recipe.Validate(); err != nil {
		return nil, err
	}
	s.recipeTitleMu.Lock()
	defer s.recipeTitleMu.Unlock()
	if err := s.ensureUniqueRecipeTitle(ctx, recipe.Title, ""); err != nil {
		return nil, err
	}

	if err := s.repo.CreateRecipe(ctx, recipe); err != nil {
		return nil, fmt.Errorf("pantry: failed to create recipe: %w", err)
	}

	return recipe, nil
}

func (s *Service) GetRecipe(ctx context.Context, id string) (*domain.Recipe, error) {
	return s.repo.GetRecipe(ctx, id)
}

type RecipeImportFailure struct {
	Title string `json:"title"`
	Error string `json:"error"`
}

type RecipeImportResult struct {
	Created []*domain.Recipe  `json:"created"`
	Failed  []RecipeImportFailure `json:"failed"`
}

func (s *Service) ImportRecipes(ctx context.Context, entries []CreateRecipeRequest) (*RecipeImportResult, error) {
	if len(entries) == 0 || len(entries) > 100 {
		return nil, fmt.Errorf("pantry: recipe import must contain between 1 and 100 records")
	}
	result := &RecipeImportResult{
		Created: make([]*domain.Recipe, 0, len(entries)),
		Failed: make([]RecipeImportFailure, 0),
	}
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		title := strings.TrimSpace(entry.Title)
		key := normalizeRecipeTitle(title)
		if title == "" {
			result.Failed = append(result.Failed, RecipeImportFailure{Title: title, Error: domain.ErrInvalidRecipeTitle.Error()})
			continue
		}
		if _, exists := seen[key]; exists {
			result.Failed = append(result.Failed, RecipeImportFailure{Title: title, Error: domain.ErrDuplicateRecipeTitle.Error()})
			continue
		}
		seen[key] = struct{}{}
		recipe, err := s.CreateRecipe(ctx, entry)
		if err != nil {
			result.Failed = append(result.Failed, RecipeImportFailure{Title: title, Error: err.Error()})
			continue
		}
		result.Created = append(result.Created, recipe)
	}
	return result, nil
}

func (s *Service) UpdateRecipe(ctx context.Context, id string, req CreateRecipeRequest) (*domain.Recipe, error) {
	existing, err := s.repo.GetRecipe(ctx, id)
	if err != nil {
		return nil, err
	}
	normalizedIngredients, err := normalizeRecipeIngredients(req.Ingredients)
	if err != nil { return nil, err }

	ingredients := make([]domain.RecipeIngredient, len(normalizedIngredients))
	for i, ing := range normalizedIngredients {
		ingredients[i] = domain.RecipeIngredient{
			ID:           uuid.NewString(),
			RecipeID:     id,
			PantryItemID: ing.PantryItemID,
			Name:          ing.Name,
			Quantity:      ing.Quantity,
			Unit:          ing.Unit,
			IsOptional:    ing.IsOptional,
			Allergens:     ing.Allergens,
			Substitutions: ing.Substitutions,
		}
	}

	existing.Title = req.Title
	existing.Description = req.Description
	existing.Category = req.Category
	existing.PortionsBase = req.PortionsBase
	existing.PrepTimeMinutes = req.PrepTimeMinutes
	existing.CookTimeMinutes = req.CookTimeMinutes
	existing.Instructions = req.Instructions
	existing.ImageURL = req.ImageURL
	existing.Appliances = req.Appliances
	existing.Equipment = req.Equipment
	existing.Allergens = req.Allergens
	existing.Nutrition = req.Nutrition
	existing.Storage = req.Storage
	existing.Tags = req.Tags
	existing.PrepAhead = req.PrepAhead
	existing.PersonalNotes = req.PersonalNotes
	existing.FamilyRating = req.FamilyRating
	existing.Ingredients = ingredients
	existing.UpdatedAt = time.Now().UTC()

	if err := existing.Validate(); err != nil {
		return nil, err
	}
	s.recipeTitleMu.Lock()
	defer s.recipeTitleMu.Unlock()
	if err := s.ensureUniqueRecipeTitle(ctx, existing.Title, existing.ID); err != nil {
		return nil, err
	}

	if err := s.repo.UpdateRecipe(ctx, existing); err != nil {
		return nil, fmt.Errorf("pantry: failed to update recipe: %w", err)
	}

	return existing, nil
}

func (s *Service) DeleteRecipe(ctx context.Context, id string) error {
	return s.repo.DeleteRecipe(ctx, id)
}

func (s *Service) ListRecipes(ctx context.Context, category domain.RecipeCategory) ([]domain.Recipe, error) {
	return s.repo.ListRecipes(ctx, category)
}

// ListRecipesPage returns one page of full recipe records. SQLite implements the
// optional paged repository contract so ingredients are loaded only for this page.
func (s *Service) ListRecipesPage(ctx context.Context, filter domain.RecipeListFilter) ([]domain.Recipe, int, error) {
	if repo, ok := s.repo.(domain.PagedRecipeRepository); ok {
		return repo.ListRecipesPage(ctx, filter)
	}

	recipes, err := s.repo.ListRecipes(ctx, filter.Category)
	if err != nil {
		return nil, 0, err
	}
	search := strings.ToLower(strings.TrimSpace(filter.Search))
	ids := make(map[string]struct{}, len(filter.IDs))
	for _, id := range filter.IDs { ids[id] = struct{}{} }
	filtered := make([]domain.Recipe, 0, len(recipes))
	for _, recipe := range recipes {
		if filter.FilterIDs {
			if _, ok := ids[recipe.ID]; !ok { continue }
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(recipe.Title), search) ||
				strings.Contains(strings.ToLower(recipe.Description), search) ||
				strings.Contains(strings.ToLower(recipe.Instructions), search)
			for _, ingredient := range recipe.Ingredients {
				if strings.Contains(strings.ToLower(ingredient.Name), search) { matched = true; break }
			}
			for _, tag := range recipe.Tags {
				if strings.Contains(strings.ToLower(tag), search) { matched = true; break }
			}
			if !matched { continue }
		}
		excluded := false
		for _, allergen := range filter.ExcludeAllergens {
			for _, value := range recipe.Allergens {
				if strings.EqualFold(value, allergen) { excluded = true; break }
			}
			for _, ingredient := range recipe.Ingredients {
				for _, value := range ingredient.Allergens {
					if strings.EqualFold(value, allergen) { excluded = true; break }
				}
				if excluded { break }
			}
			if excluded { break }
		}
		if !excluded { filtered = append(filtered, recipe) }
	}
	if filter.OnlyCookable {
		cookable, cookErr := s.findCookableRecipes(ctx, filtered)
		if cookErr != nil {
			return nil, 0, cookErr
		}
		cookableIDs := make(map[string]struct{}, len(cookable))
		for _, result := range cookable {
			if result.IsCookable {
				cookableIDs[result.Recipe.ID] = struct{}{}
			}
		}
		cookableRecipes := filtered[:0]
		for _, recipe := range filtered {
			if _, ok := cookableIDs[recipe.ID]; ok {
				cookableRecipes = append(cookableRecipes, recipe)
			}
		}
		filtered = cookableRecipes
	}
	total := len(filtered)
	start := filter.Offset
	if start < 0 { start = 0 }
	if start > total { start = total }
	limit := filter.Limit
	if limit <= 0 { limit = 25 }
	end := start + limit
	if end > total { end = total }
	return filtered[start:end], total, nil
}

type CookableRecipeResult struct {
	Recipe            domain.Recipe `json:"recipe"`
	IsCookable        bool          `json:"is_cookable"`
	AvailablePercent  float64       `json:"available_percent"`
	MissingIngredient []string      `json:"missing_ingredients"`
}

// FindCookableRecipes checks all recipes against the currently available pantry items.
func (s *Service) FindCookableRecipes(ctx context.Context) ([]CookableRecipeResult, error) {
	recipes, err := s.repo.ListRecipes(ctx, "")
	if err != nil {
		return nil, err
	}
	return s.findCookableRecipes(ctx, recipes)
}

// FindCookableRecipesFor evaluates only the recipe IDs in the current UI page.
// It prevents the catalogue view from loading every recipe just to calculate
// availability badges for the visible cards.
func (s *Service) FindCookableRecipesFor(ctx context.Context, recipeIDs []string) ([]CookableRecipeResult, error) {
	recipes := make([]domain.Recipe, 0, len(recipeIDs))
	seen := make(map[string]struct{}, len(recipeIDs))
	for _, id := range recipeIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		recipe, err := s.repo.GetRecipe(ctx, id)
		if err != nil {
			if errors.Is(err, domain.ErrRecipeNotFound) {
				continue
			}
			return nil, err
		}
		recipes = append(recipes, *recipe)
	}
	return s.findCookableRecipes(ctx, recipes)
}

func (s *Service) findCookableRecipes(ctx context.Context, recipes []domain.Recipe) ([]CookableRecipeResult, error) {
	pantryItems, err := s.repo.ListPantryItems(ctx, "", "")
	if err != nil {
		return nil, err
	}

	byID := make(map[string]domain.PantryItem, len(pantryItems))
	byName := make(map[string]domain.PantryItem, len(pantryItems))
	for _, it := range pantryItems {
		byID[it.ID] = it
		byName[strings.ToLower(strings.TrimSpace(it.Name))] = it
	}

	results := make([]CookableRecipeResult, 0, len(recipes))
	for _, rec := range recipes {
		if len(rec.Ingredients) == 0 {
			results = append(results, CookableRecipeResult{Recipe: rec, IsCookable: true, AvailablePercent: 100})
			continue
		}

		matchedCount := 0
		requiredCount := 0
		var missing []string
		for _, ing := range rec.Ingredients {
			if ing.IsOptional {
				continue
			}
			requiredCount++
			var matchedItem *domain.PantryItem
			if ing.PantryItemID != nil {
				if it, ok := byID[*ing.PantryItemID]; ok {
					matchedItem = &it
				}
			}
			if matchedItem == nil {
				if it, ok := byName[strings.ToLower(strings.TrimSpace(ing.Name))]; ok {
					matchedItem = &it
				}
			}
			if matchedItem != nil && matchedItem.Quantity >= ing.Quantity {
				matchedCount++
			} else {
				missing = append(missing, ing.Name)
			}
		}
		pct := 100.0
		if requiredCount > 0 {
			pct = float64(matchedCount) / float64(requiredCount) * 100.0
		}
		results = append(results, CookableRecipeResult{
			Recipe: rec, IsCookable: matchedCount == requiredCount,
			AvailablePercent: pct, MissingIngredient: missing,
		})
	}
	return results, nil
}

// --- MEAL PLANNING ---

type CreateMealPlanRequest struct {
	PlanDate     string          `json:"plan_date"`
	MealType     domain.MealType `json:"meal_type"`
	RecipeID     *string         `json:"recipe_id,omitempty"`
	CustomTitle  *string         `json:"custom_title,omitempty"`
	PersonsCount int             `json:"persons_count"`
	Notes        *string         `json:"notes,omitempty"`
}

func (s *Service) CreateMealPlan(ctx context.Context, req CreateMealPlanRequest) (*domain.MealPlan, error) {
	now := time.Now().UTC()
	if req.PersonsCount < 1 {
		req.PersonsCount = 1
	}

	plan := &domain.MealPlan{
		ID:           uuid.NewString(),
		PlanDate:     req.PlanDate,
		MealType:     req.MealType,
		RecipeID:     req.RecipeID,
		CustomTitle:  req.CustomTitle,
		PersonsCount: req.PersonsCount,
		Notes:        req.Notes,
		Status:       domain.MealStatusPlanned,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := plan.Validate(); err != nil {
		return nil, err
	}

	if plan.RecipeID != nil && *plan.RecipeID != "" {
		recipe, err := s.repo.GetRecipe(ctx, *plan.RecipeID)
		if err == nil {
			plan.Recipe = recipe
		}
	}

	if err := s.repo.CreateMealPlan(ctx, plan); err != nil {
		return nil, fmt.Errorf("pantry: failed to create meal plan: %w", err)
	}

	return plan, nil
}

type MealPlanImportFailure struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type MealPlanImportResult struct {
	Created []*domain.MealPlan    `json:"created"`
	Skipped int                   `json:"skipped"`
	Failed  []MealPlanImportFailure `json:"failed"`
}

func (s *Service) ImportMealPlans(ctx context.Context, entries []CreateMealPlanRequest) (*MealPlanImportResult, error) {
	if len(entries) == 0 || len(entries) > 100 {
		return nil, fmt.Errorf("pantry: meal-plan import must contain between 1 and 100 records")
	}
	existing, err := s.repo.ListMealPlans(ctx, "", "")
	if err != nil { return nil, err }
	slots := make(map[string]struct{}, len(existing)+len(entries))
	for _, plan := range existing {
		slots[plan.PlanDate+"|"+string(plan.MealType)] = struct{}{}
	}
	result := &MealPlanImportResult{
		Created: make([]*domain.MealPlan, 0, len(entries)),
		Failed: make([]MealPlanImportFailure, 0),
	}
	for index, entry := range entries {
		slot := strings.TrimSpace(entry.PlanDate) + "|" + string(entry.MealType)
		if _, duplicate := slots[slot]; duplicate {
			result.Skipped++
			continue
		}
		plan, createErr := s.CreateMealPlan(ctx, entry)
		if createErr != nil {
			result.Failed = append(result.Failed, MealPlanImportFailure{Index: index, Error: createErr.Error()})
			continue
		}
		slots[slot] = struct{}{}
		result.Created = append(result.Created, plan)
	}
	return result, nil
}

func (s *Service) GetMealPlan(ctx context.Context, id string) (*domain.MealPlan, error) {
	return s.repo.GetMealPlan(ctx, id)
}

func (s *Service) UpdateMealPlan(ctx context.Context, id string, req CreateMealPlanRequest) (*domain.MealPlan, error) {
	existing, err := s.repo.GetMealPlan(ctx, id)
	if err != nil {
		return nil, err
	}

	existing.PlanDate = req.PlanDate
	existing.MealType = req.MealType
	existing.RecipeID = req.RecipeID
	existing.CustomTitle = req.CustomTitle
	existing.PersonsCount = req.PersonsCount
	existing.Notes = req.Notes
	existing.UpdatedAt = time.Now().UTC()

	if err := existing.Validate(); err != nil {
		return nil, err
	}

	if err := s.repo.UpdateMealPlan(ctx, existing); err != nil {
		return nil, fmt.Errorf("pantry: failed to update meal plan: %w", err)
	}

	return existing, nil
}

func (s *Service) DeleteMealPlan(ctx context.Context, id string) error {
	return s.repo.DeleteMealPlan(ctx, id)
}

func (s *Service) ListMealPlans(ctx context.Context, startDate, endDate string) ([]domain.MealPlan, error) {
	return s.repo.ListMealPlans(ctx, startDate, endDate)
}

// ConsumeMealPlan marks a meal plan as consumed and automatically scales & decucts ingredients from pantry.
// If an ingredient's remaining quantity falls <= min_threshold, it publishes an alert and adds to the shopping list!
func (s *Service) ConsumeMealPlan(ctx context.Context, id string) (*domain.MealPlan, error) {
	plan, err := s.repo.GetMealPlan(ctx, id)
	if err != nil {
		return nil, err
	}

	if plan.Status == domain.MealStatusConsumed {
		return plan, nil // Already consumed
	}

	// If linked to a recipe, deduct proportionally
	if plan.RecipeID != nil && *plan.RecipeID != "" {
		recipe, err := s.repo.GetRecipe(ctx, *plan.RecipeID)
		if err == nil && recipe != nil {
			plan.Recipe = recipe
			scaledIngredients := recipe.ScaleIngredients(plan.PersonsCount)

			// Load all pantry items for matching
			pantryList, _ := s.repo.ListPantryItems(ctx, "", "")
			byID := make(map[string]domain.PantryItem)
			byName := make(map[string]domain.PantryItem)
			for _, it := range pantryList {
				byID[it.ID] = it
				byName[strings.ToLower(strings.TrimSpace(it.Name))] = it
			}

			for _, ing := range scaledIngredients {
				var targetID string
				if ing.PantryItemID != nil && *ing.PantryItemID != "" {
					targetID = *ing.PantryItemID
				} else if it, found := byName[strings.ToLower(strings.TrimSpace(ing.Name))]; found {
					targetID = it.ID
				}

				if targetID != "" {
					// Deduct stock proportionally
					updated, err := s.repo.AdjustPantryQuantity(ctx, targetID, -ing.Quantity)
					if err == nil && updated != nil {
						if updated.IsLowStock() {
							s.publishLowStockEvent(updated)
						}
					}
				}
			}
		}
	}

	now := time.Now().UTC()
	plan.Status = domain.MealStatusConsumed
	plan.ConsumedAt = &now
	plan.UpdatedAt = now

	if err := s.repo.MarkMealPlanConsumed(ctx, id, now); err != nil {
		return nil, fmt.Errorf("pantry: failed to mark meal plan consumed: %w", err)
	}

	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.MealPlanConsumed,
			OccurredAt: now,
			Payload:    plan,
			Source:     "pantry_service",
		})
	}

	return plan, nil
}


type MealSuggestion struct {
    PlanDate string `json:"plan_date"`
    MealType domain.MealType `json:"meal_type"`
    Recipe domain.Recipe `json:"recipe"`
    PersonsCount int `json:"persons_count"`
    IsCookable bool `json:"is_cookable"`
    AvailablePercent float64 `json:"available_percent"`
    MissingIngredients []domain.ScaledIngredient `json:"missing_ingredients,omitempty"`
    ExpiringIngredients []string `json:"expiring_ingredients,omitempty"`
}

type SuggestedShoppingItem struct {
    Name string `json:"name"`
    Quantity float64 `json:"quantity"`
    Unit domain.Unit `json:"unit"`
}

type MealPlanningSuggestions struct {
    StartDate string `json:"start_date"`
    Days int `json:"days"`
    PersonsCount int `json:"persons_count"`
    Suggestions []MealSuggestion `json:"suggestions"`
    ShoppingList []SuggestedShoppingItem `json:"shopping_list"`
}

// SuggestMealPlans proposes lunch and dinner slots without creating plans or
// consuming stock. It ranks complete recipes first, then ingredient coverage,
// and exposes the missing quantities as an actionable shopping list.
func (s *Service) SuggestMealPlans(ctx context.Context, startDate string, days, persons int) (*MealPlanningSuggestions, error) {
    start, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
    if err != nil { return nil, domain.ErrInvalidMealDate }
    if days < 1 || days > 14 { return nil, fmt.Errorf("pantry: planning horizon must be between 1 and 14 days") }
    if persons < 1 || persons > 20 { return nil, domain.ErrInvalidPersonsCount }
    end := start.AddDate(0,0,days-1)
    recipes, err := s.repo.ListRecipes(ctx, "")
    if err != nil { return nil, fmt.Errorf("pantry: list recipes for suggestions: %w", err) }
    items, err := s.repo.ListPantryItems(ctx, "", "")
    if err != nil { return nil, fmt.Errorf("pantry: list stock for suggestions: %w", err) }
    plans, err := s.repo.ListMealPlans(ctx, start.Format("2006-01-02"), end.Format("2006-01-02"))
    if err != nil { return nil, fmt.Errorf("pantry: list existing meal plans: %w", err) }

    byID := make(map[string]domain.PantryItem,len(items))
    byName := make(map[string]domain.PantryItem,len(items))
    for _, item := range items {
        byID[item.ID] = item
        byName[strings.ToLower(strings.TrimSpace(item.Name))] = item
    }
    type ranked struct { recipe domain.Recipe; available float64; cookable bool; missing []domain.ScaledIngredient; expiring []string; prep int }
    rankedRecipes := make([]ranked,0,len(recipes))
    for _, recipe := range recipes {
        scaled := recipe.ScaleIngredients(persons)
        matched, required := 0,0
        missing := make([]domain.ScaledIngredient,0)
        expiring := make([]string,0)
        for _, ingredient := range scaled {
            if ingredient.IsOptional { continue }
            required++
            var item domain.PantryItem
            found := false
            if ingredient.PantryItemID != nil { item, found = byID[*ingredient.PantryItemID] }
            if !found { item, found = byName[strings.ToLower(strings.TrimSpace(ingredient.Name))] }
            if found && item.Quantity >= ingredient.Quantity && item.Unit == ingredient.Unit {
                matched++
                if item.IsExpiringSoon(time.Now(), 7) { expiring = append(expiring, ingredient.Name) }
            } else {
                missing = append(missing,ingredient)
            }
        }
        available := 100.0
        if required > 0 { available = float64(matched)/float64(required)*100 }
        rankedRecipes = append(rankedRecipes,ranked{recipe:recipe,available:available,cookable:matched==required,missing:missing,expiring:expiring,prep:recipe.PrepTimeMinutes+recipe.CookTimeMinutes})
    }
    sort.SliceStable(rankedRecipes,func(i,j int) bool {
        a,b := rankedRecipes[i],rankedRecipes[j]
        if a.cookable != b.cookable { return a.cookable }
        if len(a.expiring) != len(b.expiring) { return len(a.expiring) > len(b.expiring) }
        if a.available != b.available { return a.available > b.available }
        if a.prep != b.prep { return a.prep < b.prep }
        return strings.ToLower(a.recipe.Title) < strings.ToLower(b.recipe.Title)
    })
    existing := make(map[string]bool,len(plans))
    for _, plan := range plans {
        if plan.Status == domain.MealStatusPlanned { existing[plan.PlanDate+":"+string(plan.MealType)] = true }
    }
    result := &MealPlanningSuggestions{StartDate:start.Format("2006-01-02"),Days:days,PersonsCount:persons,
        Suggestions:make([]MealSuggestion,0,days*2),ShoppingList:make([]SuggestedShoppingItem,0)}
    shoppingIndex := make(map[string]int)
    used := make(map[string]bool)
    slots := []domain.MealType{domain.MealLunch,domain.MealDinner}
    for day := 0; day < days; day++ {
        date := start.AddDate(0,0,day).Format("2006-01-02")
        for _, slot := range slots {
            if existing[date+":"+string(slot)] || len(rankedRecipes)==0 { continue }
            choice := -1
            for i, candidate := range rankedRecipes {
                if !used[candidate.recipe.ID] { choice=i; break }
            }
            if choice < 0 { choice = day % len(rankedRecipes) }
            selected := rankedRecipes[choice]
            used[selected.recipe.ID]=true
            result.Suggestions=append(result.Suggestions,MealSuggestion{
                PlanDate:date,MealType:slot,Recipe:selected.recipe,PersonsCount:persons,
                IsCookable:selected.cookable,AvailablePercent:math.Round(selected.available*10)/10,
                MissingIngredients:append([]domain.ScaledIngredient(nil),selected.missing...),
                ExpiringIngredients:append([]string(nil),selected.expiring...),
            })
            for _, missing := range selected.missing {
                key:=strings.ToLower(strings.TrimSpace(missing.Name))+":"+string(missing.Unit)
                if i,ok:=shoppingIndex[key];ok { result.ShoppingList[i].Quantity+=missing.Quantity } else {
                    shoppingIndex[key]=len(result.ShoppingList)
                    result.ShoppingList=append(result.ShoppingList,SuggestedShoppingItem{Name:missing.Name,Quantity:missing.Quantity,Unit:missing.Unit})
                }
            }
        }
    }
    return result,nil
}

// --- RECEIPT OCR & IMPORT ---

// ParseReceipt analyzes raw receipt plain text and returns structured line items, categories, and totals.
func (s *Service) ParseReceipt(ctx context.Context, rawText string) (*domain.Receipt, error) {
	return s.ocrParser.ParseText(rawText)
}

type ImportReceiptRequest struct {
	DocumentType     string               `json:"document_type"`
	StoreName        string               `json:"store_name"`
	Date             string               `json:"date"`
	Items            []domain.ReceiptItem `json:"items"`
	TotalAmount      float64              `json:"total_amount"`
	Confidence       float64              `json:"confidence"`
	AutoAddToFinance bool                 `json:"auto_add_to_finance"`
	AutoUpdatePantry bool                 `json:"auto_update_pantry"`
}

type UpdateReceiptRequest struct {
	DocumentType string               `json:"document_type"`
	StoreName    string               `json:"store_name"`
	Date         string               `json:"date"`
	Items        []domain.ReceiptItem `json:"items"`
	TotalAmount  float64              `json:"total_amount"`
}

// ImportReceipt persists recognized items into the pantry and automatically records the expense in Home Finance!
type receiptInventoryPlan struct {
	before   *domain.PantryItem
	updated  *domain.PantryItem
	created  *domain.PantryItem
}

type receiptInventoryMutation struct {
	before   *domain.PantryItem
	createdID string
}

// ImportReceipt validates the complete request before mutating any state.
// Pantry mutations are compensated if a later pantry write or finance write
// fails, preventing the common retry case from duplicating stock quantities.
func (s *Service) ImportReceipt(ctx context.Context, req ImportReceiptRequest) (*domain.ReceiptImportResult, error) {
	receiptRepo, ok := s.repo.(domain.ReceiptHistoryRepository)
	if !ok || receiptRepo == nil {
		return nil, ErrReceiptHistoryUnavailable
	}
	documentType := strings.ToLower(strings.TrimSpace(req.DocumentType))
	if documentType == "" {
		documentType = "receipt"
	}
	if documentType != "receipt" && documentType != "invoice" {
		return nil, fmt.Errorf("%w: unsupported financial document type %q", ErrInvalidReceiptImport, documentType)
	}
	if documentType == "invoice" {
		req.AutoUpdatePantry = false
	}
	req.DocumentType = documentType
	if len(req.Items) > 500 {
		return nil, fmt.Errorf("%w: receipt contains too many items", ErrInvalidReceiptImport)
	}
	if math.IsNaN(req.TotalAmount) || math.IsInf(req.TotalAmount, 0) || req.TotalAmount < 0 || req.TotalAmount > 1_000_000 {
		return nil, fmt.Errorf("%w: receipt total amount is invalid", ErrInvalidReceiptImport)
	}
	req.StoreName = strings.TrimSpace(req.StoreName)
	if req.StoreName == "" {
		req.StoreName = "Supermercato"
	}
	if len(req.StoreName) > 150 {
		return nil, fmt.Errorf("%w: store name is too long", ErrInvalidReceiptImport)
	}
	now := time.Now().UTC()
	if req.Date == "" {
		req.Date = now.Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", req.Date); err != nil {
		return nil, fmt.Errorf("%w: receipt date must use YYYY-MM-DD", ErrInvalidReceiptImport)
	}
	if math.IsNaN(req.Confidence) || math.IsInf(req.Confidence, 0) {
		return nil, fmt.Errorf("%w: receipt confidence is invalid", ErrInvalidReceiptImport)
	}
	req.Confidence = math.Max(0, math.Min(1, req.Confidence))
	if req.AutoAddToFinance && req.TotalAmount > 0 && s.financeApp == nil {
		return nil, ErrReceiptFinanceUnavailable
	}

	// Validate the exact purchase lines for history, preserving separate offers,
	// discounts and repeated products. Stock merging happens in a second pass.
	receiptItems, err := normalizeReceiptImportItems(req.Items, false)
	if err != nil {
		return nil, err
	}
	items, err := normalizeReceiptImportItems(req.Items, req.AutoUpdatePantry)
	if err != nil {
		return nil, err
	}
	result := &domain.ReceiptImportResult{ExpenseAmount: req.TotalAmount}
	var plans []receiptInventoryPlan
	if req.AutoUpdatePantry {
		plans = make([]receiptInventoryPlan, 0, len(items))
		for _, item := range items {
			existing, lookupErr := s.repo.GetPantryItemByName(ctx, item.Name)
			switch {
			case lookupErr == nil && existing != nil:
				if existing.Unit != item.Unit {
					return nil, fmt.Errorf("%w: %q is stored as %q but the receipt uses %q",
						ErrReceiptInventoryConflict, item.Name, existing.Unit, item.Unit)
				}
				before := clonePantryItem(existing)
				updated := clonePantryItem(existing)
				updated.Quantity += item.Quantity
				if math.IsNaN(updated.Quantity) || math.IsInf(updated.Quantity, 0) || updated.Quantity > 1_000_000 {
					return nil, fmt.Errorf("%w: merged quantity for %q exceeds the supported limit", ErrInvalidReceiptImport, item.Name)
				}
				updated.Cost = receiptUnitCost(item)
				updated.UpdatedAt = now
				if err := updated.Validate(); err != nil {
					return nil, fmt.Errorf("%w: merged pantry item %q is invalid: %v",
						ErrInvalidReceiptImport, item.Name, err)
				}
				plans = append(plans, receiptInventoryPlan{before: before, updated: updated})
			case errors.Is(lookupErr, domain.ErrItemNotFound) || (lookupErr == nil && existing == nil):
				newItem := &domain.PantryItem{
					ID:           uuid.NewString(),
					Name:         item.Name,
					Category:     item.Category,
					Quantity:     item.Quantity,
					Unit:         item.Unit,
					MinThreshold: 1.0,
					Location:     domain.LocationPantry,
					Cost:         receiptUnitCost(item),
					CreatedAt:    now,
					UpdatedAt:    now,
				}
				if err := newItem.Validate(); err != nil {
					return nil, fmt.Errorf("%w: pantry item %q is invalid: %v",
						ErrInvalidReceiptImport, item.Name, err)
				}
				plans = append(plans, receiptInventoryPlan{created: newItem})
			default:
				return nil, fmt.Errorf("pantry: failed to find existing receipt item %q: %w", item.Name, lookupErr)
			}
		}
	}

	applied := make([]receiptInventoryMutation, 0, len(plans))
	for _, plan := range plans {
		if plan.updated != nil {
			if err := s.repo.UpdatePantryItem(ctx, plan.updated); err != nil {
				rollbackErr := s.rollbackReceiptInventory(applied)
				return nil, errors.Join(fmt.Errorf("pantry: failed to update receipt item %q: %w", plan.updated.Name, err), rollbackErr)
			}
			applied = append(applied, receiptInventoryMutation{before: plan.before})
			result.ItemsUpdated++
			continue
		}
		if err := s.repo.CreatePantryItem(ctx, plan.created); err != nil {
			rollbackErr := s.rollbackReceiptInventory(applied)
			return nil, errors.Join(fmt.Errorf("pantry: failed to create receipt item %q: %w", plan.created.Name, err), rollbackErr)
		}
		applied = append(applied, receiptInventoryMutation{createdID: plan.created.ID})
		result.ItemsAdded++
	}

	// Financial registration follows stock prevalidation. If a later history
	// write fails, both stock and the new financial movement are compensated.
	var recordedExpense *domainFinance.Expense
	if req.AutoAddToFinance && req.TotalAmount > 0 {
		expDate := now
		if parsedDate, err := time.Parse("2006-01-02", req.Date); err == nil {
			expDate = parsedDate
		}

		category := domainFinance.CategoryFood
		subcategory := domainFinance.SubcategoryGroceries
		title := receiptExpenseTitle(documentType, req.StoreName)
		if documentType == "invoice" {
			category = domainFinance.CategoryOther
			subcategory = ""
		}
		notes := receiptExpenseNotes(documentType, receiptItems)
		exp, err := s.financeApp.RecordExpense(ctx, title, req.TotalAmount, category, subcategory, expDate, false, notes)
		if err != nil {
			rollbackErr := s.rollbackReceiptInventory(applied)
			return nil, errors.Join(fmt.Errorf("pantry: failed to record receipt expense: %w", err), rollbackErr)
		}
		if exp != nil {
			recordedExpense = exp
			result.ExpenseID = &exp.ID
		}
	}

	savedReceipt := &domain.Receipt{
		ID: uuid.NewString(), StoreName: req.StoreName, Date: req.Date,
		DocumentType: documentType, Items: receiptItems, TotalAmount: req.TotalAmount,
		Confidence: req.Confidence, ExpenseID: result.ExpenseID,
		AutoAddToFinance: req.AutoAddToFinance, AutoUpdatePantry: req.AutoUpdatePantry,
	}
	if err := receiptRepo.CreateReceipt(ctx, savedReceipt); err != nil {
		rollbackErr := s.rollbackReceiptInventory(applied)
		var financeRollbackErr error
		if recordedExpense != nil {
			if deleter, supported := s.financeApp.(FinanceExpenseDeleter); supported {
				financeRollbackErr = deleter.DeleteExpense(ctx, recordedExpense.ID)
			} else {
				financeRollbackErr = errors.New("finance movement could not be compensated after receipt history failure")
			}
		}
		return nil, errors.Join(fmt.Errorf("pantry: failed to save receipt history: %w", err), rollbackErr, financeRollbackErr)
	}
	result.ReceiptID = &savedReceipt.ID

	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.ReceiptProcessed,
			OccurredAt: now,
			Payload:    result,
			Source:     "pantry_service",
		})
	}
	return result, nil
}

// ListReceiptHistory returns the most recent saved purchases.
func (s *Service) ListReceiptHistory(ctx context.Context, limit int) ([]domain.Receipt, error) {
	repo, ok := s.repo.(domain.ReceiptHistoryRepository)
	if !ok || repo == nil {
		return nil, ErrReceiptHistoryUnavailable
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	return repo.ListReceipts(ctx, limit)
}

// UpdateReceipt updates a saved purchase and its linked finance movement.
// It never replays stock changes: present pantry quantities are edited separately.
func (s *Service) UpdateReceipt(ctx context.Context, id string, req UpdateReceiptRequest) (*domain.Receipt, error) {
	repo, ok := s.repo.(domain.ReceiptHistoryRepository)
	if !ok || repo == nil {
		return nil, ErrReceiptHistoryUnavailable
	}
	existing, err := repo.GetReceipt(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	storeName := strings.TrimSpace(req.StoreName)
	if storeName == "" || len(storeName) > 150 {
		return nil, fmt.Errorf("%w: store name is required and must be under 150 characters", ErrInvalidReceiptImport)
	}
	if _, err := time.Parse("2006-01-02", req.Date); err != nil {
		return nil, fmt.Errorf("%w: receipt date must use YYYY-MM-DD", ErrInvalidReceiptImport)
	}
	if math.IsNaN(req.TotalAmount) || math.IsInf(req.TotalAmount, 0) || req.TotalAmount < 0 || req.TotalAmount > 1000000 {
		return nil, fmt.Errorf("%w: receipt total amount is invalid", ErrInvalidReceiptImport)
	}
	documentType := strings.ToLower(strings.TrimSpace(req.DocumentType))
	if documentType == "" {
		documentType = existing.DocumentType
	}
	if documentType != "receipt" && documentType != "invoice" {
		return nil, fmt.Errorf("%w: unsupported document type", ErrInvalidReceiptImport)
	}
	items, err := normalizeReceiptImportItems(req.Items, false)
	if err != nil {
		return nil, err
	}

	var updater FinanceExpenseUpdater
	var previousExpense *domainFinance.Expense
	if existing.ExpenseID != nil && *existing.ExpenseID != "" {
		var supported bool
		updater, supported = s.financeApp.(FinanceExpenseUpdater)
		if !supported {
			return nil, ErrReceiptFinanceUnavailable
		}
		previousExpense, err = updater.GetExpenseByID(ctx, *existing.ExpenseID)
		if err != nil {
			return nil, fmt.Errorf("pantry: linked finance movement not found: %w", err)
		}
		updatedExpense := *previousExpense
		updatedExpense.Title = receiptExpenseTitle(documentType, storeName)
		updatedExpense.Amount = req.TotalAmount
		updatedExpense.ExpenseDate, _ = time.Parse("2006-01-02", req.Date)
		updatedExpense.Notes = receiptExpenseNotes(documentType, items)
		if documentType == "invoice" {
			updatedExpense.Category = domainFinance.CategoryOther
			updatedExpense.Subcategory = ""
		} else {
			updatedExpense.Category = domainFinance.CategoryFood
			updatedExpense.Subcategory = domainFinance.SubcategoryGroceries
		}
		if err := updater.UpdateExpense(ctx, &updatedExpense); err != nil {
			return nil, fmt.Errorf("pantry: failed to update linked finance movement: %w", err)
		}
	}

	updated := *existing
	updated.StoreName = storeName
	updated.Date = req.Date
	updated.DocumentType = documentType
	if documentType == "invoice" {
		updated.AutoUpdatePantry = false
	}
	updated.Items = items
	updated.TotalAmount = req.TotalAmount
	updated.UpdatedAt = time.Now().UTC()
	if err := repo.UpdateReceipt(ctx, &updated); err != nil {
		if updater != nil && previousExpense != nil {
			if rollbackErr := updater.UpdateExpense(ctx, previousExpense); rollbackErr != nil {
				return nil, errors.Join(fmt.Errorf("pantry: failed to update receipt history: %w", err), fmt.Errorf("pantry: failed to restore linked finance movement: %w", rollbackErr))
			}
		}
		return nil, fmt.Errorf("pantry: failed to update receipt history: %w", err)
	}
	return &updated, nil
}

func receiptExpenseTitle(documentType, storeName string) string {
	if documentType == "invoice" {
		return fmt.Sprintf("Fattura %s", storeName)
	}
	return fmt.Sprintf("Spesa %s", storeName)
}

func receiptExpenseNotes(documentType string, items []domain.ReceiptItem) string {
	label := "scontrino"
	if documentType == "invoice" {
		label = "fattura"
	}
	itemNames := make([]string, 0, len(items))
	for _, item := range items {
		itemNames = append(itemNames, fmt.Sprintf("%s (%.3g %s)", item.Name, item.Quantity, item.Unit))
	}
	return fmt.Sprintf("Import da %s: %s", label, strings.Join(itemNames, ", "))
}
func normalizeReceiptImportItems(input []domain.ReceiptItem, forPantry bool) ([]domain.ReceiptItem, error) {
	items := make([]domain.ReceiptItem, 0, len(input))
	positions := make(map[string]int, len(input))
	validUnits := map[domain.Unit]bool{
		domain.UnitPiece: true, domain.UnitGram: true, domain.UnitKilogram: true,
		domain.UnitMillilit: true, domain.UnitLiter: true, domain.UnitPack: true,
	}
	validCategories := make(map[domain.Category]bool, len(domain.ValidCategories))
	for _, category := range domain.ValidCategories {
		validCategories[category] = true
	}

	for index, item := range input {
		item.Name = strings.TrimSpace(item.Name)
		maxNameLength := 200
		if forPantry {
			maxNameLength = 150
		}
		if item.Name == "" || len(item.Name) > maxNameLength {
			return nil, fmt.Errorf("%w: item %d has an invalid name", ErrInvalidReceiptImport, index+1)
		}
		if math.IsNaN(item.Quantity) || math.IsInf(item.Quantity, 0) || item.Quantity <= 0 || item.Quantity > 1_000_000 {
			return nil, fmt.Errorf("%w: item %d has an invalid quantity", ErrInvalidReceiptImport, index+1)
		}
		if math.IsNaN(item.TotalPrice) || math.IsInf(item.TotalPrice, 0) || item.TotalPrice < 0 || item.TotalPrice > 1_000_000 {
			return nil, fmt.Errorf("%w: item %d has an invalid total price", ErrInvalidReceiptImport, index+1)
		}
		if math.IsNaN(item.UnitPrice) || math.IsInf(item.UnitPrice, 0) || item.UnitPrice < 0 || item.UnitPrice > 1_000_000 {
			return nil, fmt.Errorf("%w: item %d has an invalid unit price", ErrInvalidReceiptImport, index+1)
		}
		if item.Unit == "" {
			item.Unit = domain.UnitPiece
		}
		if !validUnits[item.Unit] {
			return nil, fmt.Errorf("%w: item %d has an unsupported measurement unit", ErrInvalidReceiptImport, index+1)
		}
		if item.Category == "" {
			item.Category = domain.CategoryOther
		}
		if !validCategories[item.Category] {
			return nil, fmt.Errorf("%w: item %d has an unsupported category", ErrInvalidReceiptImport, index+1)
		}
		if item.UnitPrice == 0 && item.TotalPrice > 0 {
			item.UnitPrice = item.TotalPrice / item.Quantity
		}

		key := strings.ToLower(item.Name)
		if !forPantry {
			items = append(items, item)
			continue
		}
		if position, exists := positions[key]; exists {
			current := &items[position]
			if current.Unit != item.Unit {
				return nil, fmt.Errorf("%w: duplicate receipt lines for %q use different units", ErrReceiptInventoryConflict, item.Name)
			}
			current.Quantity += item.Quantity
			current.TotalPrice += item.TotalPrice
			if current.Category == domain.CategoryOther && item.Category != domain.CategoryOther {
				current.Category = item.Category
			}
			current.UnitPrice = current.TotalPrice / current.Quantity
			if current.Quantity > 1_000_000 || current.TotalPrice > 1_000_000 {
				return nil, fmt.Errorf("%w: combined item %q exceeds the supported limit", ErrInvalidReceiptImport, item.Name)
			}
			continue
		}
		positions[key] = len(items)
		items = append(items, item)
	}
	return items, nil
}

func receiptUnitCost(item domain.ReceiptItem) float64 {
	if item.UnitPrice > 0 {
		return item.UnitPrice
	}
	if item.Quantity > 0 {
		return item.TotalPrice / item.Quantity
	}
	return item.TotalPrice
}

func clonePantryItem(item *domain.PantryItem) *domain.PantryItem {
	if item == nil {
		return nil
	}
	copy := *item
	if item.ExpirationDate != nil {
		value := *item.ExpirationDate
		copy.ExpirationDate = &value
	}
	if item.Barcode != nil {
		value := *item.Barcode
		copy.Barcode = &value
	}
	return &copy
}

func (s *Service) rollbackReceiptInventory(applied []receiptInventoryMutation) error {
	if len(applied) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var rollbackErrors []error
	for index := len(applied) - 1; index >= 0; index-- {
		change := applied[index]
		if change.before != nil {
			if err := s.repo.UpdatePantryItem(ctx, change.before); err != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("restore pantry item %q: %w", change.before.Name, err))
			}
			continue
		}
		if change.createdID != "" {
			if err := s.repo.DeletePantryItem(ctx, change.createdID); err != nil && !errors.Is(err, domain.ErrItemNotFound) {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("remove newly added pantry item %q: %w", change.createdID, err))
			}
		}
	}
	if len(rollbackErrors) == 0 {
		return nil
	}
	return errors.Join(rollbackErrors...)
}

// Helpers

func (s *Service) publishLowStockEvent(item *domain.PantryItem) {
	if s.bus != nil {
		_ = s.bus.Publish(context.Background(), events.Event{
			ID:         uuid.NewString(),
			Type:       events.PantryLowStock,
			OccurredAt: time.Now().UTC(),
			Payload:    item,
			Source:     "pantry_service",
		})
	}

	// Add to shopping list if shopping integration is present
	if s.shoppingApp != nil {
		qtyStr := fmt.Sprintf("%.0f %s", math.Max(1.0, item.MinThreshold*2-item.Quantity), item.Unit)
		_ = s.shoppingApp.AddItem(context.Background(), item.Name, qtyStr, string(item.Category), "Dispensa Automatica")
	}
}
