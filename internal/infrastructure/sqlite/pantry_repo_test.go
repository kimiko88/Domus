package sqlite_test

import (
	"context"
	"math"
	"testing"
	"time"

	domain "github.com/domus-hub/domus/internal/domain/pantry"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
)

func setupPantryTestDB(t *testing.T) *sqlite.PantryRepository {
	t.Helper()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path:    ":memory:",
		WALMode: false,
	})
	if err != nil {
		t.Fatalf("failed to open memory db: %v", err)
	}

	ctx := context.Background()
	if err := sqlite.Migrate(ctx, db); err != nil {
		t.Fatalf("failed to run migrations: %v", err)
	}

	return sqlite.NewPantryRepository(db)
}

func TestPantryItemRepositoryCRUD(t *testing.T) {
	repo := setupPantryTestDB(t)
	ctx := context.Background()

	exp := "2026-10-25"
	item := &domain.PantryItem{
		Name:           "Pasta Spaghetti 500g",
		Category:       domain.CategoryPantry,
		Quantity:       3.0,
		Unit:           domain.UnitPiece,
		MinThreshold:   1.0,
		ExpirationDate: &exp,
		Location:       domain.LocationPantry,
		Cost:           1.19,
	}

	// 1. Create
	if err := repo.CreatePantryItem(ctx, item); err != nil {
		t.Fatalf("failed to create pantry item: %v", err)
	}

	// 2. Get by ID
	fetched, err := repo.GetPantryItem(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get pantry item: %v", err)
	}
	if fetched.Name != item.Name || fetched.Quantity != 3.0 {
		t.Errorf("mismatched fetched item: %+v", fetched)
	}
	if fetched.UnitCost <= 0 || math.Abs(fetched.UnitCost-(item.Cost/item.Quantity)) > 1e-9 {
		t.Fatalf("expected unit cost to be derived from acquisition cost and original quantity, got %.8f", fetched.UnitCost)
	}

	// 3. Get by Name
	byName, err := repo.GetPantryItemByName(ctx, "pasta spaghetti 500G")
	if err != nil || byName == nil {
		t.Fatalf("failed to get by case-insensitive name: %v", err)
	}

	// 4. Adjust Quantity
	updated, err := repo.AdjustPantryQuantity(ctx, item.ID, -2.5)
	if err != nil {
		t.Fatalf("failed to adjust quantity: %v", err)
	}
	if updated.Quantity != 0.5 {
		t.Errorf("expected 0.5 after deduction, got %.1f", updated.Quantity)
	}
	if math.Abs(updated.UnitCost-fetched.UnitCost) > 1e-9 {
		t.Fatalf("unit cost must remain stable after stock consumption: before %.8f, after %.8f", fetched.UnitCost, updated.UnitCost)
	}

	// 5. Low stock list (0.5 <= 1.0 threshold)
	lowStock, err := repo.ListLowStockPantryItems(ctx)
	if err != nil {
		t.Fatalf("failed to list low stock: %v", err)
	}
	if len(lowStock) != 1 {
		t.Errorf("expected 1 low stock item, got %d", len(lowStock))
	}

	// 6. Delete
	if err := repo.DeletePantryItem(ctx, item.ID); err != nil {
		t.Fatalf("failed to delete item: %v", err)
	}
	_, err = repo.GetPantryItem(ctx, item.ID)
	if err == nil {
		t.Errorf("expected ErrItemNotFound after delete")
	}
}

func TestPantryRepositoryKeepsExplicitZeroUnitCost(t *testing.T) {
	repo := setupPantryTestDB(t)
	ctx := context.Background()

	item := &domain.PantryItem{
		Name: "Prodotto senza prezzo unitario",
		Category: domain.CategoryPantry,
		Quantity: 500,
		Unit: domain.UnitGram,
		Location: domain.LocationPantry,
		Cost: 2.50,
		UnitCost: 0,
		UnitCostProvided: true,
	}
	if err := repo.CreatePantryItem(ctx, item); err != nil {
		t.Fatalf("failed to create pantry item: %v", err)
	}
	fetched, err := repo.GetPantryItem(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to reload pantry item: %v", err)
	}
	if fetched.UnitCost != 0 {
		t.Fatalf("expected explicit zero unit cost to be preserved, got %.6f", fetched.UnitCost)
	}
}

func TestRecipeAndMealPlanRepository(t *testing.T) {
	repo := setupPantryTestDB(t)
	ctx := context.Background()

	// 1. Create Recipe with ingredients
	recipe := &domain.Recipe{
		Title:        "Risotto allo Zafferano",
		Category:     domain.RecipeFirstCourse,
		Appliances:   []string{"fornello", "frullatore a immersione"},
		Equipment:    []string{"casseruola", "mestolo"},
		PortionsBase: 4,
		Instructions: "Tostare il riso, aggiungere brodo bollente e zafferano.",
		Allergens: []string{"glutine", "latte"},
		Nutrition: &domain.RecipeNutrition{CaloriesKcal: 420, ProteinG: 12, CarbsG: 62, FatG: 11, FiberG: 3},
		Storage: &domain.RecipeStorage{FridgeDays: 2, FreezerDays: 30, Notes: "Conservare in contenitore ermetico."},
		Tags: []string{"tradizionale", "pranzo"},
		PrepAhead: []domain.RecipePrepTask{{Title: "Preparare il brodo", DurationMinutes: 20, Notes: "Si può fare il giorno prima."}},
		PersonalNotes: "Mantecare fuori dal fuoco.",
		FamilyRating: 4.5,
		Ingredients: []domain.RecipeIngredient{
			{Name: "Riso Carnaroli", Quantity: 320, Unit: domain.UnitGram, Allergens: []string{"glutine"}, Substitutions: []domain.RecipeIngredientSubstitution{{Name: "Riso Arborio", Quantity: 320, Unit: domain.UnitGram, Note: "Stessa quantità.", Allergens: []string{"soia"}}}},
			{Name: "Zafferano", Quantity: 1, Unit: domain.UnitPiece},
			{Name: "Burro", Quantity: 40, Unit: domain.UnitGram},
			{Name: "Parmigiano Reggiano", Quantity: 60, Unit: domain.UnitGram},
		},
	}

	if err := repo.CreateRecipe(ctx, recipe); err != nil {
		t.Fatalf("failed to create recipe: %v", err)
	}

	// Leftover inventory items retain a nullable reference to their source recipe.
	leftover := &domain.PantryItem{
		Name: "Risotto allo Zafferano — avanzi",
		Category: domain.CategoryOther,
		Quantity: 1.5,
		Unit: domain.UnitPiece,
		Location: domain.LocationFridge,
		SourceRecipeID: &recipe.ID,
	}
	if err := repo.CreatePantryItem(ctx, leftover); err != nil {
		t.Fatalf("failed to save recipe leftovers: %v", err)
	}
	loadedLeftover, err := repo.GetPantryItem(ctx, leftover.ID)
	if err != nil {
		t.Fatalf("failed to reload recipe leftovers: %v", err)
	}
	if loadedLeftover.SourceRecipeID == nil || *loadedLeftover.SourceRecipeID != recipe.ID {
		t.Fatalf("expected leftover to retain source recipe ID %q, got %#v", recipe.ID, loadedLeftover.SourceRecipeID)
	}

	fetchedRecipe, err := repo.GetRecipe(ctx, recipe.ID)
	if err != nil {
		t.Fatalf("failed to get recipe: %v", err)
	}
	if len(fetchedRecipe.Ingredients) != 4 {
		t.Fatalf("expected 4 ingredients loaded, got %d", len(fetchedRecipe.Ingredients))
	}
	if len(fetchedRecipe.Appliances) != 2 || fetchedRecipe.Appliances[0] != "fornello" {
		t.Fatalf("expected recipe appliances to persist, got %#v", fetchedRecipe.Appliances)
	}
	if len(fetchedRecipe.Equipment) != 2 || fetchedRecipe.Equipment[1] != "mestolo" {
		t.Fatalf("expected recipe equipment to persist, got %#v", fetchedRecipe.Equipment)
	}
	if len(fetchedRecipe.Allergens) != 2 || fetchedRecipe.Allergens[1] != "latte" {
		t.Fatalf("expected recipe allergens to persist, got %#v", fetchedRecipe.Allergens)
	}
	if fetchedRecipe.Nutrition == nil || fetchedRecipe.Nutrition.CaloriesKcal != 420 || fetchedRecipe.Nutrition.FiberG != 3 {
		t.Fatalf("expected nutrition to persist, got %#v", fetchedRecipe.Nutrition)
	}
	if fetchedRecipe.Storage == nil || fetchedRecipe.Storage.FridgeDays != 2 || fetchedRecipe.Storage.FreezerDays != 30 {
		t.Fatalf("expected storage data to persist, got %#v", fetchedRecipe.Storage)
	}
	if len(fetchedRecipe.Tags) != 2 || len(fetchedRecipe.PrepAhead) != 1 || fetchedRecipe.PersonalNotes == "" || fetchedRecipe.FamilyRating != 4.5 {
		t.Fatalf("expected tags, make-ahead tasks, notes and rating to persist: %#v", fetchedRecipe)
	}
	if len(fetchedRecipe.Ingredients[0].Allergens) != 1 || len(fetchedRecipe.Ingredients[0].Substitutions) != 1 || fetchedRecipe.Ingredients[0].Substitutions[0].Name != "Riso Arborio" || len(fetchedRecipe.Ingredients[0].Substitutions[0].Allergens) != 1 || fetchedRecipe.Ingredients[0].Substitutions[0].Allergens[0] != "soia" {
		t.Fatalf("expected ingredient allergens and substitutions to persist, got %#v", fetchedRecipe.Ingredients[0])
	}

	recipe.Appliances = []string{"piano a induzione"}
	recipe.Equipment = []string{"padella"}
	recipe.Allergens = []string{"latte"}
	recipe.Nutrition = &domain.RecipeNutrition{CaloriesKcal: 390, ProteinG: 10, CarbsG: 58, FatG: 9, FiberG: 4}
	recipe.Storage = &domain.RecipeStorage{FridgeDays: 3, FreezerDays: 20}
	recipe.Tags = []string{"rivisitato"}
	recipe.PrepAhead = []domain.RecipePrepTask{{Title: "Pesare il riso"}}
	recipe.PersonalNotes = "Aggiungere pepe nero."
	recipe.FamilyRating = 5
	recipe.Ingredients[0].Allergens = []string{"glutine", "soia"}
	recipe.Ingredients[0].Substitutions = []domain.RecipeIngredientSubstitution{{Name: "Riso integrale", Quantity: 320, Unit: domain.UnitGram, Allergens: []string{"sesamo"}}}
	if err := repo.UpdateRecipe(ctx, recipe); err != nil {
		t.Fatalf("failed to update recipe equipment: %v", err)
	}
	updatedRecipe, err := repo.GetRecipe(ctx, recipe.ID)
	if err != nil { t.Fatalf("failed to reload updated recipe: %v", err) }
	if len(updatedRecipe.Appliances) != 1 || updatedRecipe.Appliances[0] != "piano a induzione" {
		t.Fatalf("expected updated appliances, got %#v", updatedRecipe.Appliances)
	}
	if len(updatedRecipe.Equipment) != 1 || updatedRecipe.Equipment[0] != "padella" {
		t.Fatalf("expected updated equipment, got %#v", updatedRecipe.Equipment)
	}
	if updatedRecipe.Nutrition == nil || updatedRecipe.Nutrition.CaloriesKcal != 390 || updatedRecipe.FamilyRating != 5 || updatedRecipe.PersonalNotes == "" {
		t.Fatalf("expected enriched metadata updates, got %#v", updatedRecipe)
	}
	if len(updatedRecipe.Ingredients[0].Allergens) != 2 || len(updatedRecipe.Ingredients[0].Substitutions) != 1 || updatedRecipe.Ingredients[0].Substitutions[0].Name != "Riso integrale" || len(updatedRecipe.Ingredients[0].Substitutions[0].Allergens) != 1 || updatedRecipe.Ingredients[0].Substitutions[0].Allergens[0] != "sesamo" {
		t.Fatalf("expected updated ingredient metadata, got %#v", updatedRecipe.Ingredients[0])
	}

	// 2. Create Meal Plan
	plan := &domain.MealPlan{
		PlanDate:     "2026-10-19",
		MealType:     domain.MealDinner,
		RecipeID:     &recipe.ID,
		PersonsCount: 6,
		Status:       domain.MealStatusPlanned,
	}

	if err := repo.CreateMealPlan(ctx, plan); err != nil {
		t.Fatalf("failed to create meal plan: %v", err)
	}

	plans, err := repo.ListMealPlans(ctx, "2026-10-18", "2026-10-20")
	if err != nil {
		t.Fatalf("failed to list meal plans: %v", err)
	}
	if len(plans) != 1 {
		t.Fatalf("expected 1 meal plan, got %d", len(plans))
	}
	if plans[0].Recipe == nil || plans[0].Recipe.Title != "Risotto allo Zafferano" {
		t.Errorf("expected recipe joined into meal plan")
	}

	// 3. Mark consumed
	now := time.Now().UTC()
	if err := repo.MarkMealPlanConsumed(ctx, plan.ID, now); err != nil {
		t.Fatalf("failed to mark consumed: %v", err)
	}

	consumedPlan, err := repo.GetMealPlan(ctx, plan.ID)
	if err != nil {
		t.Fatalf("failed to get plan: %v", err)
	}
	if consumedPlan.Status != domain.MealStatusConsumed || consumedPlan.ConsumedAt == nil {
		t.Errorf("expected plan status consumed with timestamp")
	}
}

func TestRecipeRepositoryRejectsDuplicateTitles(t *testing.T) {
	repo := setupPantryTestDB(t)
	ctx := context.Background()

	first := &domain.Recipe{Title: "Risotto alla Milanese", Category: domain.RecipeFirstCourse, PortionsBase: 2, Instructions: "Preparare il risotto."}
	if err := repo.CreateRecipe(ctx, first); err != nil {
		t.Fatalf("failed to create first recipe: %v", err)
	}

	duplicate := &domain.Recipe{Title: "  RISOTTO ALLA MILANESE  ", Category: domain.RecipeFirstCourse, PortionsBase: 2, Instructions: "Duplicato."}
	if err := repo.CreateRecipe(ctx, duplicate); err != domain.ErrDuplicateRecipeTitle {
		t.Fatalf("expected ErrDuplicateRecipeTitle, got %v", err)
	}

	second := &domain.Recipe{Title: "Pasta al burro", Category: domain.RecipeFirstCourse, PortionsBase: 2, Instructions: "Preparare la pasta."}
	if err := repo.CreateRecipe(ctx, second); err != nil {
		t.Fatalf("failed to create second recipe: %v", err)
	}
	second.Title = "risotto alla milanese"
	if err := repo.UpdateRecipe(ctx, second); err != domain.ErrDuplicateRecipeTitle {
		t.Fatalf("expected ErrDuplicateRecipeTitle on update, got %v", err)
	}
}

func TestPantryStockIntakeMergesSameLotAndRejectsUnitMismatch(t *testing.T) {
	repo := setupPantryTestDB(t)
	ctx := context.Background()
	barcode := "EAN-12345"
	expiry := "2027-02-01"

	first := &domain.PantryItem{
		Name: "Caffe", Category: domain.CategoryPantry, Quantity: 2,
		Unit: domain.UnitPiece, Location: domain.LocationPantry,
		Barcode: &barcode, ExpirationDate: &expiry, Cost: 2.00,
	}
	created, wasCreated, err := repo.IntakePantryItem(ctx, first)
	if err != nil { t.Fatalf("first intake failed: %v", err) }
	if !wasCreated || created.Quantity != 2 { t.Fatalf("expected new lot with quantity 2, got created=%v quantity=%v", wasCreated, created.Quantity) }

	second := &domain.PantryItem{
		Name: "Caffè", Category: domain.CategoryPantry, Quantity: 3,
		Unit: domain.UnitPiece, Location: domain.LocationPantry,
		Barcode: &barcode, ExpirationDate: &expiry, Cost: 3.00,
	}
	merged, wasCreated, err := repo.IntakePantryItem(ctx, second)
	if err != nil { t.Fatalf("second intake failed: %v", err) }
	if wasCreated { t.Fatal("same lot must be merged, not inserted as a duplicate") }
	if merged.ID != created.ID || merged.Quantity != 5 { t.Fatalf("expected original record at quantity 5, got id=%q quantity=%v", merged.ID, merged.Quantity) }
	if math.Abs(merged.Cost-5.0) > 1e-9 { t.Fatalf("expected acquisition cost to sum to 5, got %v", merged.Cost) }

	differentLot := &domain.PantryItem{
		Name: "Caffe", Category: domain.CategoryPantry, Quantity: 1,
		Unit: domain.UnitPiece, Location: domain.LocationPantry,
		Barcode: &barcode, ExpirationDate: ptrString("2027-04-01"),
	}
	other, wasCreated, err := repo.IntakePantryItem(ctx, differentLot)
	if err != nil { t.Fatalf("separate lot intake failed: %v", err) }
	if !wasCreated || other.ID == created.ID { t.Fatal("different expiry must remain a separate lot") }

	wrongUnit := &domain.PantryItem{
		Name: "Caffe", Category: domain.CategoryPantry, Quantity: 250,
		Unit: domain.UnitGram, Location: domain.LocationPantry,
		Barcode: &barcode, ExpirationDate: ptrString("2027-05-01"),
	}
	if _, _, err := repo.IntakePantryItem(ctx, wrongUnit); err != domain.ErrPantryCodeUnitConflict {
		t.Fatalf("expected unit conflict for a code used with multiple lots, got %v", err)
	}
}

func ptrString(value string) *string { return &value }
