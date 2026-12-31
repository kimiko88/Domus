package handlers

import (
	"encoding/json"
	"net/http"

	appShop "github.com/domus-hub/domus/internal/application/shopping"
	domainShop "github.com/domus-hub/domus/internal/domain/shopping"
	"github.com/go-chi/chi/v5"
)

type ShoppingHandler struct {
	svc *appShop.Service
}

func NewShoppingHandler(svc *appShop.Service) *ShoppingHandler {
	return &ShoppingHandler{svc: svc}
}

func (h *ShoppingHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListItems(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if items == nil {
		items = []*domainShop.Item{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *ShoppingHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string              `json:"name"`
		Quantity    string              `json:"quantity"`
		Category    domainShop.Category `json:"category"`
		Supermarket string              `json:"supermarket"`
		AddedBy     string              `json:"added_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "name cannot be empty")
		return
	}

	it, err := h.svc.AddItemWithStore(r.Context(), req.Name, req.Quantity, req.Category, req.Supermarket, req.AddedBy)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, it)
}

func (h *ShoppingHandler) Toggle(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		CompletedBy string `json:"completed_by"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	it, err := h.svc.ToggleItem(r.Context(), id, req.CompletedBy)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, it)
}

// Update changes optional item fields such as its supermarket or display position.
func (h *ShoppingHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Supermarket *string `json:"supermarket"`
		Position    *int    `json:"position"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if req.Supermarket == nil && req.Position == nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "at least one field must be provided")
		return
	}
	if req.Position != nil && *req.Position < 0 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "position cannot be negative")
		return
	}
	item, err := h.svc.UpdateItem(r.Context(), chi.URLParam(r, "id"), req.Supermarket, req.Position)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// Reorder persists the complete ordered sequence of shopping item IDs.
func (h *ShoppingHandler) Reorder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	items, err := h.svc.ReorderItems(r.Context(), req.IDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *ShoppingHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteItem(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (h *ShoppingHandler) ClearCompleted(w http.ResponseWriter, r *http.Request) {
	count, err := h.svc.ClearCompleted(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"cleared": count})
}
