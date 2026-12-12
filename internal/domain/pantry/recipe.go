package pantry

import (
	"math"
	"strings"
	"time"
)

// RecipeCategory represents culinary courses.
type RecipeCategory string

const (
	RecipeFirstCourse RecipeCategory = "first_course" // Primi piatti (pasta, riso, zuppe)
	RecipeMainCourse  RecipeCategory = "main_course"  // Secondi (carne, pesce, uova)
	RecipeSideDish    RecipeCategory = "side_dish"    // Contorni
	RecipeSingleDish  RecipeCategory = "single_dish"  // Piatti unici
	RecipeBreakfast   RecipeCategory = "breakfast"    // Colazioni
	RecipeDessert     RecipeCategory = "dessert"      // Dolci
	RecipeSnack       RecipeCategory = "snack"        // Spuntini / Merende
)

// RecipeIngredient links an ingredient to a recipe, optionally mapping to a pantry item.
type RecipeIngredientSubstitution struct {
	Name     string  `json:"name"`
	Quantity float64 `json:"quantity"`
	Unit     Unit    `json:"unit"`
	Note     string  `json:"note,omitempty"`
	Allergens []string `json:"allergens,omitempty"`
}

type RecipeIngredient struct {
	ID            string                        `json:"id"`
	RecipeID      string                        `json:"recipe_id"`
	PantryItemID  *string                       `json:"pantry_item_id,omitempty"`
	Name          string                        `json:"name"`
	Quantity      float64                       `json:"quantity"`
	Unit          Unit                          `json:"unit"`
	IsOptional    bool                          `json:"is_optional"`
	Allergens     []string                      `json:"allergens,omitempty"`
	Substitutions []RecipeIngredientSubstitution `json:"substitutions,omitempty"`
}

type RecipeNutrition struct {
	CaloriesKcal float64 `json:"calories_kcal"`
	ProteinG     float64 `json:"protein_g"`
	CarbsG       float64 `json:"carbs_g"`
	FatG         float64 `json:"fat_g"`
	FiberG       float64 `json:"fiber_g"`
}

type RecipeStorage struct {
	FridgeDays  int    `json:"fridge_days"`
	FreezerDays int    `json:"freezer_days"`
	Notes       string `json:"notes,omitempty"`
}

type RecipePrepTask struct {
	Title           string `json:"title"`
	DurationMinutes int    `json:"duration_minutes,omitempty"`
	Notes           string `json:"notes,omitempty"`
}

// Recipe defines a culinary preparation with base portions and ingredients.
type Recipe struct {
	ID              string             `json:"id"`
	Title           string             `json:"title"`
	Description     string             `json:"description,omitempty"`
	Category        RecipeCategory     `json:"category"`
	PortionsBase    int                `json:"portions_base"` // Default portion size (e.g. 2 or 4)
	PrepTimeMinutes int                `json:"prep_time_minutes"`
	CookTimeMinutes int                `json:"cook_time_minutes"`
	Instructions    string             `json:"instructions"`
	ImageURL        *string            `json:"image_url,omitempty"`
	Appliances      []string           `json:"appliances,omitempty"`
	Equipment       []string           `json:"equipment,omitempty"`
	Allergens       []string           `json:"allergens,omitempty"`
	Nutrition       *RecipeNutrition   `json:"nutrition,omitempty"`
	Storage         *RecipeStorage     `json:"storage,omitempty"`
	Tags            []string           `json:"tags,omitempty"`
	PrepAhead       []RecipePrepTask   `json:"prep_ahead,omitempty"`
	PersonalNotes   string             `json:"personal_notes,omitempty"`
	FamilyRating    float64            `json:"family_rating,omitempty"`
	Ingredients     []RecipeIngredient `json:"ingredients,omitempty"`
	CreatedAt       time.Time          `json:"created_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
}

func isValidRecipeUnit(unit Unit) bool {
	switch unit {
	case UnitPiece, UnitGram, UnitKilogram, UnitMillilit, UnitLiter, UnitPack:
		return true
	default:
		return false
	}
}

func normalizeRecipeEquipment(values []string) ([]string, error) {
	if len(values) > 20 {
		return nil, ErrInvalidRecipeEquipment
	}
	unique := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		item := strings.TrimSpace(value)
		if item == "" {
			return nil, ErrInvalidRecipeEquipment
		}
		if len([]rune(item)) > 80 {
			return nil, ErrInvalidRecipeEquipment
		}
		key := strings.ToLower(item)
		if _, exists := unique[key]; exists {
			continue
		}
		unique[key] = struct{}{}
		normalized = append(normalized, item)
	}
	return normalized, nil
}

// Validate checks recipe integrity.
func (r *Recipe) Validate() error {
	normalized := strings.Join(strings.Fields(r.Title), " ")
	if normalized == "" {
		return ErrInvalidRecipeTitle
	}
	r.Title = normalized
	if r.PortionsBase < 1 {
		return ErrInvalidPortions
	}
	if r.Category == "" {
		r.Category = RecipeMainCourse
	}
	var err error
	r.Appliances, err = normalizeRecipeEquipment(r.Appliances)
	if err != nil {
		return err
	}
	r.Equipment, err = normalizeRecipeEquipment(r.Equipment)
	if err != nil { return err }
	r.Allergens, err = normalizeRecipeEquipment(r.Allergens)
	if err != nil { return err }
	r.Tags, err = normalizeRecipeEquipment(r.Tags)
	if err != nil { return err }
	if r.Nutrition != nil {
		values := []float64{r.Nutrition.CaloriesKcal, r.Nutrition.ProteinG, r.Nutrition.CarbsG, r.Nutrition.FatG, r.Nutrition.FiberG}
		for _, value := range values { if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 { return ErrInvalidRecipeMetadata } }
	}
	if r.Storage != nil && (r.Storage.FridgeDays < 0 || r.Storage.FridgeDays > 365 || r.Storage.FreezerDays < 0 || r.Storage.FreezerDays > 730 || len(r.Storage.Notes) > 500) { return ErrInvalidRecipeMetadata }
	if r.FamilyRating < 0 || r.FamilyRating > 5 { return ErrInvalidRecipeMetadata }
	if len(r.PersonalNotes) > 2000 || len(r.PrepAhead) > 20 { return ErrInvalidRecipeMetadata }
	for _, task := range r.PrepAhead { if strings.TrimSpace(task.Title) == "" || len(task.Title) > 120 || task.DurationMinutes < 0 || task.DurationMinutes > 1440 || len(task.Notes) > 500 { return ErrInvalidRecipeMetadata } }
	for i := range r.Ingredients {
		ingredient := &r.Ingredients[i]
		if strings.TrimSpace(ingredient.Name) == "" || len(ingredient.Name) > 150 || ingredient.Quantity <= 0 || math.IsNaN(ingredient.Quantity) || math.IsInf(ingredient.Quantity, 0) || !isValidRecipeUnit(ingredient.Unit) {
			return ErrInvalidRecipeMetadata
		}
		ingredient.Allergens, err = normalizeRecipeEquipment(ingredient.Allergens)
		if err != nil { return err }
		if len(ingredient.Substitutions) > 10 { return ErrInvalidRecipeMetadata }
		for substitutionIndex := range ingredient.Substitutions {
			substitution := &ingredient.Substitutions[substitutionIndex]
			if strings.TrimSpace(substitution.Name) == "" || len(substitution.Name) > 100 || substitution.Quantity <= 0 || math.IsNaN(substitution.Quantity) || math.IsInf(substitution.Quantity, 0) || len(substitution.Note) > 240 || !isValidRecipeUnit(substitution.Unit) { return ErrInvalidRecipeMetadata }
			substitution.Allergens, err = normalizeRecipeEquipment(substitution.Allergens)
			if err != nil { return err }
		}
	}
	return nil
}

// ScaledIngredient represents the exact dose needed for a specific number of diners.
type ScaledIngredient struct {
	Name         string  `json:"name"`
	PantryItemID *string `json:"pantry_item_id,omitempty"`
	Quantity     float64 `json:"quantity"`
	Unit         Unit    `json:"unit"`
	IsOptional   bool    `json:"is_optional"`
}

// ScaleIngredients calculates the exact ingredient quantities proportional to the given number of diners.
// Formula: ScaledQuantity = (BaseQuantity / PortionsBase) * personsCount
func (r *Recipe) ScaleIngredients(personsCount int) []ScaledIngredient {
	if personsCount <= 0 {
		personsCount = 1
	}
	base := float64(r.PortionsBase)
	if base <= 0 {
		base = 1.0
	}
	multiplier := float64(personsCount) / base

	scaled := make([]ScaledIngredient, len(r.Ingredients))
	for i, ing := range r.Ingredients {
		scaled[i] = ScaledIngredient{
			Name:         ing.Name,
			PantryItemID: ing.PantryItemID,
			Quantity:     ing.Quantity * multiplier,
			Unit:         ing.Unit,
			IsOptional:   ing.IsOptional,
		}
	}
	return scaled
}
