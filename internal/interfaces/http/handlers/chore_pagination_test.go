package handlers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appchore "github.com/domus-hub/domus/internal/application/chore"
	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	"github.com/domus-hub/domus/internal/interfaces/http/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func TestChoreHandler_PaginationSummaryAndCalendarRange(t *testing.T) {
	repos, bus := setupTestEnvironment(t)
	service := appchore.NewService(repos.Chores, bus)
	handler := handlers.NewChoreHandler(repos.Chores, service)
	router := chi.NewRouter()
	router.Get("/chores", handler.List)
	router.Get("/chores/summary", handler.Summary)
	router.Post("/chores", handler.Create)

	today := time.Now().UTC().Truncate(24 * time.Hour)
	for i := 1; i <= 11; i++ {
		due := today.Add(time.Duration(i%2) * 24 * time.Hour)
		body, err := json.Marshal(map[string]any{
			"title": fmt.Sprintf("Attivita %02d", i),
			"priority": "medium",
			"due_date": due.Format(time.RFC3339),
		})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/chores", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusCreated, rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/chores?page=1&page_size=10", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var page struct {
		Items []domainchore.Chore `json:"items"`
		Total int `json:"total"`
		Page int `json:"page"`
		PageSize int `json:"page_size"`
		TotalPages int `json:"total_pages"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 10)
	require.Equal(t, 11, page.Total)
	require.Equal(t, 2, page.TotalPages)

	req = httptest.NewRequest(http.MethodGet, "/chores?page=2&page_size=10", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)

	from := today.Format("2006-01-02")
	before := today.Add(24 * time.Hour).Format("2006-01-02")
	req = httptest.NewRequest(http.MethodGet, "/chores?page=1&page_size=25&from="+from+"&before="+before, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, 5, page.Total)
	for _, item := range page.Items {
		require.NotNil(t, item.DueDate)
		require.Equal(t, from, item.DueDate.UTC().Format("2006-01-02"))
	}

	req = httptest.NewRequest(http.MethodGet, "/chores?q=Attivita%2002&page=1&page_size=10", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, 1, page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, "Attivita 02", page.Items[0].Title)

	// The date filters accept RFC3339 values as well as YYYY-MM-DD values.
	fromRFC3339 := today.Format(time.RFC3339)
	beforeRFC3339 := today.Add(24 * time.Hour).Format(time.RFC3339)
	req = httptest.NewRequest(http.MethodGet, "/chores?page=1&page_size=25&from="+fromRFC3339+"&before="+beforeRFC3339, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, 5, page.Total)

	req = httptest.NewRequest(http.MethodGet, "/chores/summary", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var stats domainchore.Stats
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stats))
	require.Equal(t, 11, stats.Total)
	require.Equal(t, 11, stats.Pending)

	req = httptest.NewRequest(http.MethodGet, "/chores?page=1&page_size=25&from=invalid", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
