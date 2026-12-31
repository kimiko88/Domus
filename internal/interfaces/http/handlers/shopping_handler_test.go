package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	appShop "github.com/domus-hub/domus/internal/application/shopping"
	domainShop "github.com/domus-hub/domus/internal/domain/shopping"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/domus-hub/domus/internal/interfaces/http/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupShoppingRouter() (*chi.Mux, *handlers.ShoppingHandler) {
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 1})
	repo := appShop.NewMemoryRepository()
	svc := appShop.NewService(repo, bus)
	h := handlers.NewShoppingHandler(svc)

	r := chi.NewRouter()
	r.Get("/shopping", h.List)
	r.Post("/shopping", h.Create)
	r.Post("/shopping/reorder", h.Reorder)
	r.Post("/shopping/{id}/toggle", h.Toggle)
	r.Put("/shopping/{id}", h.Update)
	r.Delete("/shopping/{id}", h.Delete)
	r.Post("/shopping/clear-completed", h.ClearCompleted)

	return r, h
}

func TestShoppingHandler_Endpoints(t *testing.T) {
	r, _ := setupShoppingRouter()

	// 1. Create item
	body := map[string]any{
		"name":     "Pasta di Gragnano",
		"quantity": "500g",
		"category": domainShop.CategoryGrocery,
		"added_by": "Giulia",
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/shopping", bytes.NewReader(raw))
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusCreated, rr.Code)

	var created domainShop.Item
	err := json.Unmarshal(rr.Body.Bytes(), &created)
	require.NoError(t, err)
	assert.NotEmpty(t, created.ID)
	assert.Equal(t, "Pasta di Gragnano", created.Name)

	// 2. List items
	req = httptest.NewRequest(http.MethodGet, "/shopping", nil)
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var list []domainShop.Item
	err = json.Unmarshal(rr.Body.Bytes(), &list)
	require.NoError(t, err)
	assert.Len(t, list, 1)

	// 3. Toggle item
	req = httptest.NewRequest(http.MethodPost, "/shopping/"+created.ID+"/toggle", bytes.NewReader([]byte(`{"completed_by":"Andrea"}`)))
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var toggled domainShop.Item
	err = json.Unmarshal(rr.Body.Bytes(), &toggled)
	require.NoError(t, err)
	assert.True(t, toggled.Completed)
	assert.Equal(t, "Andrea", *toggled.CompletedBy)

	// 4. Clear completed
	req = httptest.NewRequest(http.MethodPost, "/shopping/clear-completed", nil)
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	// 5. List items again -> 0
	req = httptest.NewRequest(http.MethodGet, "/shopping", nil)
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	err = json.Unmarshal(rr.Body.Bytes(), &list)
	require.NoError(t, err)
	assert.Len(t, list, 0)
}


func TestShoppingHandler_UpdateAndReorder(t *testing.T) {
	r, _ := setupShoppingRouter()

	create := func(name string) domainShop.Item {
		body, err := json.Marshal(map[string]any{"name": name, "category": domainShop.CategoryGrocery, "added_by": "Test"})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/shopping", bytes.NewReader(body))
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)
		require.Equal(t, http.StatusCreated, rr.Code)
		var item domainShop.Item
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &item))
		return item
	}
	first := create("Pasta")
	second := create("Pomodori")

	updateBody := []byte(`{"supermarket":"Coop"}`)
	req := httptest.NewRequest(http.MethodPut, "/shopping/"+first.ID, bytes.NewReader(updateBody))
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)
	var updated domainShop.Item
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &updated))
	assert.Equal(t, "Coop", updated.Supermarket)

	reorderBody, err := json.Marshal(map[string][]string{"ids": {second.ID, first.ID}})
	require.NoError(t, err)
	req = httptest.NewRequest(http.MethodPost, "/shopping/reorder", bytes.NewReader(reorderBody))
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)
	var ordered []domainShop.Item
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &ordered))
	require.Len(t, ordered, 2)
	assert.Equal(t, second.ID, ordered[0].ID)
	assert.Equal(t, 0, ordered[0].Position)
	assert.Equal(t, first.ID, ordered[1].ID)
	assert.Equal(t, 1, ordered[1].Position)

	req = httptest.NewRequest(http.MethodPut, "/shopping/"+first.ID, bytes.NewReader([]byte(`{}`)))
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}
