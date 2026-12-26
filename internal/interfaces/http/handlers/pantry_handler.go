// Package handlers contains the HTTP handlers for pantry inventory, recipes, meal planning, and receipt OCR import.
package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"context"
	"strings"
	"time"

	appPantry "github.com/domus-hub/domus/internal/application/pantry"
	domainPantry "github.com/domus-hub/domus/internal/domain/pantry"
	"github.com/go-chi/chi/v5"
)

type PantryHandler struct {
	svc *appPantry.Service
}

func NewPantryHandler(svc *appPantry.Service) *PantryHandler {
	return &PantryHandler{svc: svc}
}

// RegisterRoutes mounts all pantry, recipe, meal planning, and receipt endpoints.
func (h *PantryHandler) RegisterRoutes(r chi.Router) {
	// 1. Pantry Inventory
	r.Route("/pantry", func(pr chi.Router) {
		pr.Get("/items", h.ListItems)
		pr.Post("/items", h.CreateItem)
		pr.Post("/items/intake", h.IntakeItem)
		pr.Post("/items/import", h.ImportItems)
		pr.Get("/items/{id}", h.GetItem)
		pr.Put("/items/{id}", h.UpdateItem)
		pr.Delete("/items/{id}", h.DeleteItem)
		pr.Post("/items/{id}/adjust", h.AdjustQuantity)
		pr.Get("/expiring", h.ListExpiring)
		pr.Get("/low-stock", h.ListLowStock)
	})

	// 2. Recipes & Cookable Finder
	r.Route("/recipes", func(rr chi.Router) {
		rr.Get("/", h.ListRecipes)
		rr.Post("/", h.CreateRecipe)
		rr.Post("/import", h.ImportRecipes)
		rr.Get("/cookable", h.FindCookableRecipes)
		rr.Get("/{id}", h.GetRecipe)
		rr.Put("/{id}", h.UpdateRecipe)
		rr.Delete("/{id}", h.DeleteRecipe)
	})

	// 3. Meal Calendar
	r.Route("/meals", func(mr chi.Router) {
		mr.Get("/", h.ListMealPlans)
		mr.Post("/", h.CreateMealPlan)
		mr.Post("/import", h.ImportMealPlans)
		mr.Get("/suggestions", h.SuggestMeals)
		mr.Get("/{id}", h.GetMealPlan)
		mr.Put("/{id}", h.UpdateMealPlan)
		mr.Delete("/{id}", h.DeleteMealPlan)
		mr.Post("/{id}/consume", h.ConsumeMealPlan)
	})

	// 4. Receipt OCR & Smart Import
	r.Route("/receipts", func(rc chi.Router) {
		rc.Post("/parse", h.ParseReceipt)
		rc.Post("/parse-pdf", h.ParseReceiptPDF)
		rc.Post("/parse-image", h.ParseReceiptImage)
		rc.Post("/import", h.ImportReceipt)
		rc.Get("/", h.ListReceipts)
		rc.Put("/{id}", h.UpdateReceipt)
	})
}

// --- PANTRY ITEMS ---

func (h *PantryHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	category := domainPantry.Category(q.Get("category"))
	location := domainPantry.Location(q.Get("location"))
	page, paged, pageErr := parsePageRequest(q)
	if pageErr != nil {
		writePaginationError(w, pageErr)
		return
	}
	if paged {
		items, total, err := h.svc.ListPantryItemsPage(r.Context(), domainPantry.PantryItemListFilter{
			Category: category, Location: location, Search: q.Get("q"),
			Limit: page.PageSize, Offset: page.Offset(),
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		if items == nil { items = []domainPantry.PantryItem{} }
		writeJSON(w, http.StatusOK, page.Response(items, total))
		return
	}

	items, err := h.svc.ListPantryItems(r.Context(), category, location)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if items == nil { items = []domainPantry.PantryItem{} }
	writeJSON(w, http.StatusOK, items)
}

func (h *PantryHandler) CreateItem(w http.ResponseWriter, r *http.Request) {
	var req appPantry.CreatePantryItemRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	item, created, err := h.svc.IntakePantryItem(r.Context(), req)
	if err != nil {
		if errors.Is(err, domainPantry.ErrInvalidBarcode) || errors.Is(err, domainPantry.ErrInvalidPantryName) ||
			errors.Is(err, domainPantry.ErrInvalidQuantity) || errors.Is(err, domainPantry.ErrInvalidPantryCost) ||
			errors.Is(err, domainPantry.ErrInvalidThreshold) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		if errors.Is(err, domainPantry.ErrPantryCodeUnitConflict) {
			writeError(w, http.StatusConflict, "CODE_UNIT_CONFLICT", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	status := http.StatusOK
	if created { status = http.StatusCreated }
	writeJSON(w, status, item)
}

// IntakeItem adds incoming stock by barcode/QR/NDEF token or canonical product identity.
// Existing lots are incremented atomically rather than duplicated.
func (h *PantryHandler) IntakeItem(w http.ResponseWriter, r *http.Request) {
	var req appPantry.CreatePantryItemRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request body")
		return
	}
	item, created, err := h.svc.IntakePantryItem(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, domainPantry.ErrPantryCodeUnitConflict):
			writeError(w, http.StatusConflict, "CODE_UNIT_CONFLICT", err.Error())
		case errors.Is(err, domainPantry.ErrInvalidBarcode), errors.Is(err, domainPantry.ErrInvalidPantryName),
			errors.Is(err, domainPantry.ErrInvalidQuantity), errors.Is(err, domainPantry.ErrInvalidPantryCost),
			errors.Is(err, domainPantry.ErrInvalidThreshold):
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		}
		return
	}
	status := http.StatusOK
	if created { status = http.StatusCreated }
	writeJSON(w, status, map[string]any{"item": item, "created": created, "merged": !created})
}

// ImportItems applies a validated household JSON batch through the same idempotent
// intake path used by QR/barcode/NFC scans. A bad row does not discard successful rows.
func (h *PantryHandler) ImportItems(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Items []appPantry.CreatePantryItemRequest `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request body")
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 100 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "items must contain between 1 and 100 records")
		return
	}
	type failure struct {
		Index int    `json:"index"`
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	created := make([]domainPantry.PantryItem, 0, len(req.Items))
	updated := make([]domainPantry.PantryItem, 0, len(req.Items))
	failed := make([]failure, 0)
	for index, entry := range req.Items {
		item, wasCreated, err := h.svc.IntakePantryItem(r.Context(), entry)
		if err != nil {
			code := "IMPORT_FAILED"
			if errors.Is(err, domainPantry.ErrPantryCodeUnitConflict) { code = "CODE_UNIT_CONFLICT" }
			if errors.Is(err, domainPantry.ErrInvalidBarcode) || errors.Is(err, domainPantry.ErrInvalidPantryName) ||
				errors.Is(err, domainPantry.ErrInvalidQuantity) || errors.Is(err, domainPantry.ErrInvalidPantryCost) ||
				errors.Is(err, domainPantry.ErrInvalidThreshold) {
				code = "VALIDATION_ERROR"
			}
			failed = append(failed, failure{Index: index, Code: code, Error: err.Error()})
			continue
		}
		if wasCreated { created = append(created, *item) } else { updated = append(updated, *item) }
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"created": created,
		"updated": updated,
		"created_count": len(created),
		"updated_count": len(updated),
		"failed": failed,
		"failed_count": len(failed),
	})
}

func (h *PantryHandler) GetItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	item, err := h.svc.GetPantryItem(r.Context(), id)
	if err != nil {
		if errors.Is(err, domainPantry.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "pantry item not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *PantryHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req appPantry.CreatePantryItemRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	item, err := h.svc.UpdatePantryItem(r.Context(), id, req)
	if err != nil {
		if errors.Is(err, domainPantry.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "pantry item not found")
			return
		}
		if errors.Is(err, domainPantry.ErrDuplicatePantryItem) {
			writeError(w, http.StatusConflict, "DUPLICATE_ITEM", err.Error())
			return
		}
		if errors.Is(err, domainPantry.ErrPantryCodeUnitConflict) {
			writeError(w, http.StatusConflict, "CODE_UNIT_CONFLICT", err.Error())
			return
		}
		if errors.Is(err, domainPantry.ErrInvalidPantryName) || errors.Is(err, domainPantry.ErrInvalidQuantity) || errors.Is(err, domainPantry.ErrInvalidPantryCost) || errors.Is(err, domainPantry.ErrInvalidThreshold) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *PantryHandler) DeleteItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeletePantryItem(r.Context(), id); err != nil {
		if errors.Is(err, domainPantry.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "pantry item not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (h *PantryHandler) AdjustQuantity(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Delta float64 `json:"delta"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	item, err := h.svc.AdjustQuantity(r.Context(), id, req.Delta)
	if err != nil {
		if errors.Is(err, domainPantry.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "pantry item not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *PantryHandler) ListExpiring(w http.ResponseWriter, r *http.Request) {
	days := 3
	if dStr := r.URL.Query().Get("days"); dStr != "" {
		if d, err := strconv.Atoi(dStr); err == nil && d > 0 {
			days = d
		}
	}

	items, err := h.svc.ListExpiringItems(r.Context(), days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if items == nil {
		items = []domainPantry.PantryItem{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *PantryHandler) ListLowStock(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListLowStockItems(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if items == nil {
		items = []domainPantry.PantryItem{}
	}
	writeJSON(w, http.StatusOK, items)
}

// --- RECIPES ---

func (h *PantryHandler) ListRecipes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	category := domainPantry.RecipeCategory(q.Get("category"))
	page, paged, pageErr := parsePageRequest(q)
	if pageErr != nil {
		writePaginationError(w, pageErr)
		return
	}
	if paged {
		var ids []string
		filterIDs := false
		if raw, present := q["ids"]; present {
			filterIDs = true
			for _, value := range raw {
				for _, id := range strings.Split(value, ",") {
					id = strings.TrimSpace(id)
					if id != "" { ids = append(ids, id) }
				}
			}
			if len(ids) > 900 {
				writeError(w, http.StatusBadRequest, "INVALID_FILTER", "at most 900 recipe IDs may be filtered at once")
				return
			}
		}
		excludeAllergens := make([]string, 0)
		for _, raw := range q["exclude_allergen"] {
			for _, allergen := range strings.Split(raw, ",") {
				if allergen = strings.TrimSpace(allergen); allergen != "" {
					excludeAllergens = append(excludeAllergens, allergen)
				}
			}
		}
		onlyCookable := false
		if raw := strings.TrimSpace(q.Get("cookable")); raw != "" {
			parsed, err := strconv.ParseBool(raw)
			if err != nil {
				writeError(w, http.StatusBadRequest, "INVALID_FILTER", "cookable must be true or false")
				return
			}
			onlyCookable = parsed
		}
		filter := domainPantry.RecipeListFilter{
			Category: category, Search: q.Get("q"),
			ExcludeAllergens: excludeAllergens,
			IDs: ids, FilterIDs: filterIDs, OnlyCookable: onlyCookable,
			Limit: page.PageSize, Offset: page.Offset(),
		}
		recipes, total, err := h.svc.ListRecipesPage(r.Context(), filter)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		if recipes == nil { recipes = []domainPantry.Recipe{} }
		writeJSON(w, http.StatusOK, page.Response(recipes, total))
		return
	}

	recipes, err := h.svc.ListRecipes(r.Context(), category)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if recipes == nil { recipes = []domainPantry.Recipe{} }
	writeJSON(w, http.StatusOK, recipes)
}

func (h *PantryHandler) CreateRecipe(w http.ResponseWriter, r *http.Request) {
	var req appPantry.CreateRecipeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	recipe, err := h.svc.CreateRecipe(r.Context(), req)
	if err != nil {
		if errors.Is(err, domainPantry.ErrDuplicateRecipeTitle) {
			writeError(w, http.StatusConflict, "DUPLICATE_RECIPE_TITLE", err.Error())
			return
		}
		if errors.Is(err, domainPantry.ErrInvalidRecipeTitle) || errors.Is(err, domainPantry.ErrInvalidPortions) || errors.Is(err, domainPantry.ErrInvalidRecipeEquipment) || errors.Is(err, domainPantry.ErrInvalidRecipeMetadata) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, recipe)
}

// ImportRecipes accepts one JSON batch and returns created rows and per-row failures.
func (h *PantryHandler) ImportRecipes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Recipes []appPantry.CreateRecipeRequest `json:"recipes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request body")
		return
	}
	result, err := h.svc.ImportRecipes(r.Context(), req.Recipes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"created": result.Created,
		"created_count": len(result.Created),
		"failed": result.Failed,
		"failed_count": len(result.Failed),
	})
}

func (h *PantryHandler) GetRecipe(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	recipe, err := h.svc.GetRecipe(r.Context(), id)
	if err != nil {
		if errors.Is(err, domainPantry.ErrRecipeNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "recipe not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, recipe)
}

func (h *PantryHandler) UpdateRecipe(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req appPantry.CreateRecipeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	recipe, err := h.svc.UpdateRecipe(r.Context(), id, req)
	if err != nil {
		if errors.Is(err, domainPantry.ErrDuplicateRecipeTitle) {
			writeError(w, http.StatusConflict, "DUPLICATE_RECIPE_TITLE", err.Error())
			return
		}
		if errors.Is(err, domainPantry.ErrRecipeNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "recipe not found")
			return
		}
		if errors.Is(err, domainPantry.ErrInvalidRecipeTitle) || errors.Is(err, domainPantry.ErrInvalidPortions) || errors.Is(err, domainPantry.ErrInvalidRecipeEquipment) || errors.Is(err, domainPantry.ErrInvalidRecipeMetadata) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, recipe)
}

func (h *PantryHandler) DeleteRecipe(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteRecipe(r.Context(), id); err != nil {
		if errors.Is(err, domainPantry.ErrRecipeNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "recipe not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (h *PantryHandler) FindCookableRecipes(w http.ResponseWriter, r *http.Request) {
	var (
		cookable []appPantry.CookableRecipeResult
		err error
	)
	if raw := strings.TrimSpace(r.URL.Query().Get("ids")); raw != "" {
		ids := make([]string, 0)
		for _, id := range strings.Split(raw, ",") {
			id = strings.TrimSpace(id)
			if id != "" { ids = append(ids, id) }
		}
		if len(ids) > 100 {
			writeError(w, http.StatusBadRequest, "INVALID_FILTER", "at most 100 recipe IDs may be evaluated at once")
			return
		}
		cookable, err = h.svc.FindCookableRecipesFor(r.Context(), ids)
	} else {
		cookable, err = h.svc.FindCookableRecipes(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if cookable == nil { cookable = []appPantry.CookableRecipeResult{} }
	writeJSON(w, http.StatusOK, cookable)
}

// --- MEAL PLANS ---

// SuggestMeals proposes a date-bounded meal plan using pantry stock and existing bookings.
func (h *PantryHandler) SuggestMeals(w http.ResponseWriter, r *http.Request) {
    startDate := strings.TrimSpace(r.URL.Query().Get("start_date"))
    if startDate == "" { startDate = time.Now().Format("2006-01-02") }
    days, persons := 7, 2
    if value := r.URL.Query().Get("days"); value != "" {
        parsed, err := strconv.Atoi(value)
        if err != nil { writeError(w,http.StatusBadRequest,"VALIDATION_ERROR","days must be an integer between 1 and 14"); return }
        days = parsed
    }
    if value := r.URL.Query().Get("persons"); value != "" {
        parsed, err := strconv.Atoi(value)
        if err != nil { writeError(w,http.StatusBadRequest,"VALIDATION_ERROR","persons must be an integer between 1 and 20"); return }
        persons = parsed
    }
    result, err := h.svc.SuggestMealPlans(r.Context(),startDate,days,persons)
    if err != nil {
        writeError(w,http.StatusBadRequest,"VALIDATION_ERROR",err.Error())
        return
    }
    writeJSON(w,http.StatusOK,result)
}

func (h *PantryHandler) ListMealPlans(w http.ResponseWriter, r *http.Request) {
	startDate := r.URL.Query().Get("start_date")
	endDate := r.URL.Query().Get("end_date")

	plans, err := h.svc.ListMealPlans(r.Context(), startDate, endDate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if plans == nil {
		plans = []domainPantry.MealPlan{}
	}
	writeJSON(w, http.StatusOK, plans)
}

func (h *PantryHandler) CreateMealPlan(w http.ResponseWriter, r *http.Request) {
	var req appPantry.CreateMealPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	plan, err := h.svc.CreateMealPlan(r.Context(), req)
	if err != nil {
		if errors.Is(err, domainPantry.ErrInvalidMealDate) || errors.Is(err, domainPantry.ErrInvalidPersonsCount) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

// ImportMealPlans accepts one JSON batch and avoids duplicate date/meal-type slots.
func (h *PantryHandler) ImportMealPlans(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Meals []appPantry.CreateMealPlanRequest `json:"meals"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request body")
		return
	}
	result, err := h.svc.ImportMealPlans(r.Context(), req.Meals)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"created": result.Created,
		"created_count": len(result.Created),
		"skipped_count": result.Skipped,
		"failed": result.Failed,
		"failed_count": len(result.Failed),
	})
}

func (h *PantryHandler) GetMealPlan(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	plan, err := h.svc.GetMealPlan(r.Context(), id)
	if err != nil {
		if errors.Is(err, domainPantry.ErrMealPlanNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "meal plan not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *PantryHandler) UpdateMealPlan(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req appPantry.CreateMealPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	plan, err := h.svc.UpdateMealPlan(r.Context(), id, req)
	if err != nil {
		if errors.Is(err, domainPantry.ErrMealPlanNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "meal plan not found")
			return
		}
		if errors.Is(err, domainPantry.ErrInvalidMealDate) || errors.Is(err, domainPantry.ErrInvalidPersonsCount) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *PantryHandler) DeleteMealPlan(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteMealPlan(r.Context(), id); err != nil {
		if errors.Is(err, domainPantry.ErrMealPlanNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "meal plan not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

// ConsumeMealPlan marks the meal as consumed and proportionally decreases pantry ingredient stocks.
func (h *PantryHandler) ConsumeMealPlan(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	plan, err := h.svc.ConsumeMealPlan(r.Context(), id)
	if err != nil {
		if errors.Is(err, domainPantry.ErrMealPlanNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "meal plan not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// --- RECEIPT OCR & IMPORT ---

func (h *PantryHandler) ParseReceipt(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	var req struct {
		RawText string `json:"raw_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	receipt, err := h.svc.ParseReceipt(r.Context(), req.RawText)
	if err != nil {
		writeError(w, http.StatusBadRequest, "PARSE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

// ParseReceiptPDF extracts selectable text from a bounded PDF and reuses the receipt parser.
func (h *PantryHandler) ParseReceiptPDF(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxReceiptPDFBytes)
	pdf, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "PDF_TOO_LARGE", "PDF must be 3 MiB or smaller")
		return
	}
	rawText, err := extractPDFText(r.Context(), pdf)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, context.DeadlineExceeded) { status = http.StatusRequestTimeout }
		if strings.Contains(err.Error(), "unavailable") { status = http.StatusServiceUnavailable }
		if errors.Is(err, errPDFTextTooLarge) { status = http.StatusRequestEntityTooLarge }
		writeError(w, status, "PDF_EXTRACTION_ERROR", err.Error())
		return
	}
	receipt, err := h.svc.ParseReceipt(r.Context(), rawText)
	if err != nil {
		writeError(w, http.StatusBadRequest, "PARSE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}


 // ParseReceiptImage performs bounded server-side OCR for browsers without the
 // experimental TextDetector API (notably mobile Safari).
func (h *PantryHandler) ParseReceiptImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxReceiptImageBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "IMAGE_TOO_LARGE", "image must be 4 MB or smaller")
		return
	}
	rawText, err := extractReceiptImageText(r.Context(), data)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, context.DeadlineExceeded) { status = http.StatusRequestTimeout }
		if strings.Contains(err.Error(), "unavailable") { status = http.StatusServiceUnavailable }
		if errors.Is(err, errReceiptImageTextTooLarge) { status = http.StatusRequestEntityTooLarge }
		writeError(w, status, "IMAGE_OCR_ERROR", err.Error())
		return
	}
	receipt, err := h.svc.ParseReceipt(r.Context(), rawText)
	if err != nil {
		writeError(w, http.StatusBadRequest, "PARSE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (h *PantryHandler) ListReceipts(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			writeError(w, http.StatusBadRequest, "INVALID_LIMIT", "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	receipts, err := h.svc.ListReceiptHistory(r.Context(), limit)
	if err != nil {
		if errors.Is(err, appPantry.ErrReceiptHistoryUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "RECEIPT_HISTORY_UNAVAILABLE", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if receipts == nil { receipts = []domainPantry.Receipt{} }
	writeJSON(w, http.StatusOK, receipts)
}

func (h *PantryHandler) UpdateReceipt(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
	var req appPantry.UpdateReceiptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	receipt, err := h.svc.UpdateReceipt(r.Context(), chi.URLParam(r, "id"), req)
	if err != nil {
		switch {
		case errors.Is(err, domainPantry.ErrReceiptNotFound):
			writeError(w, http.StatusNotFound, "RECEIPT_NOT_FOUND", err.Error())
		case errors.Is(err, appPantry.ErrInvalidReceiptImport):
			writeError(w, http.StatusBadRequest, "RECEIPT_VALIDATION_ERROR", err.Error())
		case errors.Is(err, appPantry.ErrReceiptFinanceUnavailable):
			writeError(w, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", err.Error())
		case errors.Is(err, appPantry.ErrReceiptHistoryUnavailable):
			writeError(w, http.StatusServiceUnavailable, "RECEIPT_HISTORY_UNAVAILABLE", err.Error())
		case errors.Is(err, appPantry.ErrReceiptHistoryUnavailable):
			writeError(w, http.StatusServiceUnavailable, "RECEIPT_HISTORY_UNAVAILABLE", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}
func (h *PantryHandler) ImportReceipt(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
	var req appPantry.ImportReceiptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	result, err := h.svc.ImportReceipt(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, appPantry.ErrInvalidReceiptImport):
			writeError(w, http.StatusBadRequest, "RECEIPT_VALIDATION_ERROR", err.Error())
		case errors.Is(err, appPantry.ErrReceiptInventoryConflict):
			writeError(w, http.StatusConflict, "RECEIPT_INVENTORY_CONFLICT", err.Error())
		case errors.Is(err, appPantry.ErrReceiptFinanceUnavailable):
			writeError(w, http.StatusServiceUnavailable, "FINANCE_UNAVAILABLE", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
