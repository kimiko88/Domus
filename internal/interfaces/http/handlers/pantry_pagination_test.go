package handlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	appPantry "github.com/domus-hub/domus/internal/application/pantry"
	domainPantry "github.com/domus-hub/domus/internal/domain/pantry"
	"github.com/stretchr/testify/require"
)

func TestPantryHandler_PaginatedRecipeAndInventoryLists(t *testing.T) {
	router, service, _ := setupPantryHandlerTest(t)
	ctx := context.Background()

	stock, err := service.CreatePantryItem(ctx, appPantry.CreatePantryItemRequest{
		Name: "Spaghetti", Category: domainPantry.CategoryPantry,
		Quantity: 500, Unit: domainPantry.UnitGram, Location: domainPantry.LocationPantry,
	})
	require.NoError(t, err)

	for i := 1; i <= 11; i++ {
		req := appPantry.CreateRecipeRequest{
			Title: fmt.Sprintf("Piatto %02d", i),
			Category: domainPantry.RecipeFirstCourse,
			PortionsBase: 2,
		}
		switch i {
		case 1:
			req.Ingredients = []appPantry.RecipeIngredientRequest{{
				PantryItemID: &stock.ID, Name: "Spaghetti", Quantity: 200, Unit: domainPantry.UnitGram,
			}}
		case 2:
			req.Ingredients = []appPantry.RecipeIngredientRequest{{
				Name: "Zafferano", Quantity: 1, Unit: domainPantry.UnitPiece,
			}}
		}
		_, err := service.CreateRecipe(ctx, req)
		require.NoError(t, err)
	}

	for i := 1; i <= 11; i++ {
		_, err := service.CreatePantryItem(ctx, appPantry.CreatePantryItemRequest{
			Name: fmt.Sprintf("Alimento %02d", i),
			Category: domainPantry.CategoryPantry,
			Quantity: float64(i), Unit: domainPantry.UnitPiece,
			Location: domainPantry.LocationPantry,
		})
		require.NoError(t, err)
	}

	t.Run("recipe pages include count and stable page metadata", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/recipes?page=1&page_size=10", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)

		var response struct {
			Items      []domainPantry.Recipe `json:"items"`
			Total      int                   `json:"total"`
			Page       int                   `json:"page"`
			PageSize   int                   `json:"page_size"`
			TotalPages int                   `json:"total_pages"`
		}
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		require.Len(t, response.Items, 10)
		require.Equal(t, 11, response.Total)
		require.Equal(t, 1, response.Page)
		require.Equal(t, 10, response.PageSize)
		require.Equal(t, 2, response.TotalPages)

		req = httptest.NewRequest(http.MethodGet, "/recipes?page=2&page_size=10", nil)
		rr = httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		require.Len(t, response.Items, 1)
		require.Equal(t, 2, response.Page)
	})

	t.Run("recipe filters run before pagination", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/recipes?q=Piatto+10&page=1&page_size=25", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)

		var response struct {
			Items []domainPantry.Recipe `json:"items"`
			Total int                   `json:"total"`
		}
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		require.Len(t, response.Items, 1)
		require.Equal(t, 1, response.Total)
		require.Equal(t, "Piatto 10", response.Items[0].Title)
	})

	t.Run("cookable filter is evaluated in the database", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/recipes?cookable=true&page=1&page_size=25", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)

		var response struct {
			Items []domainPantry.Recipe `json:"items"`
			Total int                   `json:"total"`
		}
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		require.Equal(t, 10, response.Total) // one stocked recipe plus nine recipes with no required ingredients
		for _, recipe := range response.Items {
			require.NotEqual(t, "Piatto 02", recipe.Title)
		}
	})

	t.Run("inventory filters and pages on the server", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/pantry/items?page=1&page_size=10&q=Alimento", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)

		var response struct {
			Items []domainPantry.PantryItem `json:"items"`
			Total int                       `json:"total"`
		}
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		require.Len(t, response.Items, 10)
		require.Equal(t, 11, response.Total)

		req = httptest.NewRequest(http.MethodGet, "/pantry/items?page=1&page_size=25&q=Alimento+11", nil)
		rr = httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		require.Len(t, response.Items, 1)
		require.Equal(t, 1, response.Total)
	})

	t.Run("unsupported page sizes are rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/recipes?page=1&page_size=20", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code)
	})
}
