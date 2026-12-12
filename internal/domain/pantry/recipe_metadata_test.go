package pantry

import (
	"errors"
	"math"
	"testing"
)

func validRecipeForMetadataTest() *Recipe {
	return &Recipe{Title: "Ricetta", PortionsBase: 2}
}

func TestRecipeValidateAcceptsEnrichedMetadata(t *testing.T) {
	recipe := validRecipeForMetadataTest()
	recipe.Allergens = []string{" latte ", "LATTE", "glutine"}
	recipe.Tags = []string{" veloce ", "VELOCE", "economica"}
	recipe.Nutrition = &RecipeNutrition{CaloriesKcal: 420, ProteinG: 18, CarbsG: 50, FatG: 12, FiberG: 7}
	recipe.Storage = &RecipeStorage{FridgeDays: 2, FreezerDays: 30, Notes: "Contenitore ermetico."}
	recipe.PrepAhead = []RecipePrepTask{{Title: "Preparare il brodo", DurationMinutes: 20}}
	recipe.PersonalNotes = "Mantecare fuori dal fuoco."
	recipe.FamilyRating = 4.5
	recipe.Ingredients = []RecipeIngredient{{
		Name: "Latte", Quantity: 100, Unit: UnitMillilit,
		Allergens: []string{" latte ", "LATTE"},
		Substitutions: []RecipeIngredientSubstitution{{Name: "Bevanda di avena", Quantity: 100, Unit: UnitMillilit, Allergens: []string{" soia ", "SOIA"}}},
	}}

	if err := recipe.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if len(recipe.Allergens) != 2 || recipe.Allergens[0] != "latte" {
		t.Fatalf("expected normalized recipe allergens, got %#v", recipe.Allergens)
	}
	if len(recipe.Tags) != 2 || recipe.Tags[0] != "veloce" {
		t.Fatalf("expected normalized tags, got %#v", recipe.Tags)
	}
	if len(recipe.Ingredients[0].Allergens) != 1 || recipe.Ingredients[0].Allergens[0] != "latte" {
		t.Fatalf("expected normalized ingredient allergens, got %#v", recipe.Ingredients[0].Allergens)
	}
	if len(recipe.Ingredients[0].Substitutions[0].Allergens) != 1 || recipe.Ingredients[0].Substitutions[0].Allergens[0] != "soia" {
		t.Fatalf("expected normalized substitute allergens, got %#v", recipe.Ingredients[0].Substitutions[0].Allergens)
	}
}

func TestRecipeValidateRejectsInvalidNutritionStorageAndRating(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Recipe)
	}{
		{name: "negative calories", mutate: func(r *Recipe) { r.Nutrition = &RecipeNutrition{CaloriesKcal: -1} }},
		{name: "nan protein", mutate: func(r *Recipe) { r.Nutrition = &RecipeNutrition{ProteinG: math.NaN()} }},
		{name: "infinite carbs", mutate: func(r *Recipe) { r.Nutrition = &RecipeNutrition{CarbsG: math.Inf(1)} }},
		{name: "fridge duration out of range", mutate: func(r *Recipe) { r.Storage = &RecipeStorage{FridgeDays: 366} }},
		{name: "freezer duration out of range", mutate: func(r *Recipe) { r.Storage = &RecipeStorage{FreezerDays: 731} }},
		{name: "rating too high", mutate: func(r *Recipe) { r.FamilyRating = 5.5 }},
		{name: "rating negative", mutate: func(r *Recipe) { r.FamilyRating = -0.5 }},
		{name: "too many make-ahead tasks", mutate: func(r *Recipe) { r.PrepAhead = make([]RecipePrepTask, 21) }},
		{name: "empty make-ahead title", mutate: func(r *Recipe) { r.PrepAhead = []RecipePrepTask{{Title: " "}} }},
		{name: "invalid substitution quantity", mutate: func(r *Recipe) { r.Ingredients = []RecipeIngredient{{Name: "Latte", Substitutions: []RecipeIngredientSubstitution{{Name: "Avena", Quantity: 0}}}} }},
		{name: "ingredient quantity zero", mutate: func(r *Recipe) { r.Ingredients = []RecipeIngredient{{Name: "Latte", Quantity: 0, Unit: UnitMillilit}} }},
		{name: "ingredient unit unsupported", mutate: func(r *Recipe) { r.Ingredients = []RecipeIngredient{{Name: "Latte", Quantity: 100, Unit: Unit("cup")}} }},
		{name: "substitution unit unsupported", mutate: func(r *Recipe) { r.Ingredients = []RecipeIngredient{{Name: "Latte", Quantity: 100, Unit: UnitMillilit, Substitutions: []RecipeIngredientSubstitution{{Name: "Avena", Quantity: 100, Unit: Unit("cup")}}}} }},

		{name: "too many substitutions", mutate: func(r *Recipe) { subs := make([]RecipeIngredientSubstitution, 11); for i := range subs { subs[i] = RecipeIngredientSubstitution{Name: "Alt", Quantity: 1, Unit: UnitPiece} }; r.Ingredients = []RecipeIngredient{{Name: "Latte", Substitutions: subs}} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recipe := validRecipeForMetadataTest()
			tt.mutate(recipe)
			if err := recipe.Validate(); !errors.Is(err, ErrInvalidRecipeMetadata) {
				t.Fatalf("Validate() error = %v, want %v", err, ErrInvalidRecipeMetadata)
			}
		})
	}
}
