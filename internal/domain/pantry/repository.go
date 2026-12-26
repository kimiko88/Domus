package pantry

import (
	"context"
	"time"
)

// PantryRepository abstracts persistence for household pantry inventory items.
type PantryRepository interface {
	CreatePantryItem(ctx context.Context, item *PantryItem) error
	GetPantryItem(ctx context.Context, id string) (*PantryItem, error)
	GetPantryItemByName(ctx context.Context, name string) (*PantryItem, error)
	UpdatePantryItem(ctx context.Context, item *PantryItem) error
	DeletePantryItem(ctx context.Context, id string) error
	ListPantryItems(ctx context.Context, category Category, location Location) ([]PantryItem, error)
	ListExpiringPantryItems(ctx context.Context, days int) ([]PantryItem, error)
	ListLowStockPantryItems(ctx context.Context) ([]PantryItem, error)
	AdjustPantryQuantity(ctx context.Context, id string, delta float64) (*PantryItem, error)
}

// PantryItemListFilter contains server-side filters and bounds for inventory pages.
type PantryItemListFilter struct {
	Category Category
	Location Location
	Search   string
	Limit    int
	Offset   int
}

// PantryStockIntakeRepository provides an atomic, idempotent stock intake by
// barcode or canonical product identity. Implementations must increment existing
// quantity instead of creating a duplicate row.
type PantryStockIntakeRepository interface {
	IntakePantryItem(ctx context.Context, item *PantryItem) (*PantryItem, bool, error)
}

// PagedPantryItemRepository is an optional extension used by paginated HTTP list views.
type PagedPantryItemRepository interface {
	ListPantryItemsPage(ctx context.Context, filter PantryItemListFilter) ([]PantryItem, int, error)
}

// RecipeRepository abstracts persistence for culinary recipes and their ingredients.
type RecipeRepository interface {
	CreateRecipe(ctx context.Context, recipe *Recipe) error
	GetRecipe(ctx context.Context, id string) (*Recipe, error)
	UpdateRecipe(ctx context.Context, recipe *Recipe) error
	DeleteRecipe(ctx context.Context, id string) error
	ListRecipes(ctx context.Context, category RecipeCategory) ([]Recipe, error)
}

// RecipeListFilter contains search and pagination criteria for the recipe catalogue.
type RecipeListFilter struct {
	Category         RecipeCategory
	Search           string
	ExcludeAllergens []string
	IDs              []string
	FilterIDs        bool
	OnlyCookable     bool
	Limit            int
	Offset           int
}

// PagedRecipeRepository is an optional extension that avoids loading the complete
// recipe catalogue and all of its ingredients for a single page request.
type PagedRecipeRepository interface {
	ListRecipesPage(ctx context.Context, filter RecipeListFilter) ([]Recipe, int, error)
}

// MealPlanRepository abstracts persistence for the household dining calendar.
type MealPlanRepository interface {
	CreateMealPlan(ctx context.Context, plan *MealPlan) error
	GetMealPlan(ctx context.Context, id string) (*MealPlan, error)
	UpdateMealPlan(ctx context.Context, plan *MealPlan) error
	DeleteMealPlan(ctx context.Context, id string) error
	ListMealPlans(ctx context.Context, startDate, endDate string) ([]MealPlan, error)
	MarkMealPlanConsumed(ctx context.Context, id string, consumedAt time.Time) error
}

// Repository aggregates pantry, recipe, and meal plan persistence operations.
type Repository interface {
	PantryRepository
	RecipeRepository
	MealPlanRepository
}
