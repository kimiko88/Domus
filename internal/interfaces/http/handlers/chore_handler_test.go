package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appchore "github.com/domus-hub/domus/internal/application/chore"
	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	"github.com/domus-hub/domus/internal/interfaces/http/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChoreHandler_Lifecycle(t *testing.T) {
	repos, bus := setupTestEnvironment(t)
	choreService := appchore.NewService(repos.Chores, bus)
	handler := handlers.NewChoreHandler(repos.Chores, choreService)

	r := chi.NewRouter()
	r.Get("/chores", handler.List)
	r.Post("/chores", handler.Create)
	r.Get("/chores/{id}", handler.GetByID)
	r.Put("/chores/{id}", handler.Update)
	r.Delete("/chores/{id}", handler.Delete)
	r.Post("/chores/{id}/complete", handler.Complete)
	r.Post("/chores/{id}/reopen", handler.Reopen)

	// 1. Create a Chore with daily recurrence
	dueStr := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	createBody, _ := json.Marshal(map[string]any{
		"title":           "Pulizia filtri condizionatore",
		"description":     "Lavare e asciugare i filtri del salotto",
		"priority":        "high",
		"due_date":        dueStr,
		"recurrence_type": "daily",
		"recurrence_rule": "1",
	})
	req := httptest.NewRequest(http.MethodPost, "/chores", bytes.NewReader(createBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusCreated, w.Code)
	var created domainchore.Chore
	require.NoError(t, json.NewDecoder(w.Body).Decode(&created))
	assert.NotEmpty(t, created.ID)
	assert.Equal(t, "Pulizia filtri condizionatore", created.Title)
	assert.Equal(t, domainchore.PriorityHigh, created.Priority)
	assert.Equal(t, domainchore.StatusPending, created.Status)

	// 2. Get Chore by ID
	req = httptest.NewRequest(http.MethodGet, "/chores/"+created.ID, nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var fetched domainchore.Chore
	require.NoError(t, json.NewDecoder(w.Body).Decode(&fetched))
	assert.Equal(t, created.ID, fetched.ID)

	// 3. Update Chore
	updateBody, _ := json.Marshal(map[string]any{
		"title":       "Pulizia filtri condizionatore salotto e camera",
		"description": "Lavare filtri aria",
		"priority":    "medium",
	})
	req = httptest.NewRequest(http.MethodPut, "/chores/"+created.ID, bytes.NewReader(updateBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var updated domainchore.Chore
	require.NoError(t, json.NewDecoder(w.Body).Decode(&updated))
	assert.Equal(t, "Pulizia filtri condizionatore salotto e camera", updated.Title)
	assert.Equal(t, domainchore.PriorityMedium, updated.Priority)

	// 4. Complete Chore
	req = httptest.NewRequest(http.MethodPost, "/chores/"+created.ID+"/complete", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	// 5. Verify chore was marked as completed
	req = httptest.NewRequest(http.MethodGet, "/chores/"+created.ID, nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var afterComplete domainchore.Chore
	require.NoError(t, json.NewDecoder(w.Body).Decode(&afterComplete))
	assert.Equal(t, domainchore.StatusCompleted, afterComplete.Status)
	assert.NotNil(t, afterComplete.LastCompletedAt)

	// 6. List pending chores to verify the next occurrence was provisioned
	req = httptest.NewRequest(http.MethodGet, "/chores?status=pending", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var pendingChores []*domainchore.Chore
	require.NoError(t, json.NewDecoder(w.Body).Decode(&pendingChores))
	assert.Len(t, pendingChores, 1)
	assert.Equal(t, "Pulizia filtri condizionatore salotto e camera", pendingChores[0].Title)

	// 7. Undo completion and remove the generated next occurrence.
	req = httptest.NewRequest(http.MethodPost, "/chores/"+created.ID+"/reopen", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	req = httptest.NewRequest(http.MethodGet, "/chores/"+created.ID, nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var reopened domainchore.Chore
	require.NoError(t, json.NewDecoder(w.Body).Decode(&reopened))
	assert.Equal(t, domainchore.StatusPending, reopened.Status)
	assert.Nil(t, reopened.LastCompletedAt)
	assert.Empty(t, reopened.LastCompletedBy)

	req = httptest.NewRequest(http.MethodGet, "/chores?status=pending", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.NewDecoder(w.Body).Decode(&pendingChores))
	require.Len(t, pendingChores, 1)
	assert.Equal(t, created.ID, pendingChores[0].ID)

	// 8. Delete Chore
	req = httptest.NewRequest(http.MethodDelete, "/chores/"+created.ID, nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}



func TestChoreHandler_ReschedulingDueDateRestoresPendingState(t *testing.T) {
	tests := []struct {
		name           string
		id             string
		initialStatus  domainchore.Status
		updatedDueDate    string
		useInitialDueDate bool
		wantStatus        domainchore.Status
		wantDueDate       bool
	}{
		{name: "overdue date moved", id: "overdue-date-moved", initialStatus: domainchore.StatusOverdue, updatedDueDate: time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second).Format(time.RFC3339), wantStatus: domainchore.StatusPending, wantDueDate: true},
		{name: "overdue date cleared", id: "overdue-date-cleared", initialStatus: domainchore.StatusOverdue, updatedDueDate: "", wantStatus: domainchore.StatusPending, wantDueDate: false},
		{name: "completed date moved", id: "completed-date-moved", initialStatus: domainchore.StatusCompleted, updatedDueDate: time.Now().UTC().Add(3 * time.Hour).Truncate(time.Second).Format(time.RFC3339), wantStatus: domainchore.StatusCompleted, wantDueDate: true},
		{name: "unchanged overdue date", id: "unchanged-overdue-date", initialStatus: domainchore.StatusOverdue, useInitialDueDate: true, wantStatus: domainchore.StatusOverdue, wantDueDate: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repos, bus := setupTestEnvironment(t)
			choreService := appchore.NewService(repos.Chores, bus)
			handler := handlers.NewChoreHandler(repos.Chores, choreService)
			r := chi.NewRouter()
			r.Put("/chores/{id}", handler.Update)

			initialDue := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
			item := &domainchore.Chore{
				ID: "chore-reschedule-" + test.id,
				Title: "Pulire il filtro",
				Priority: domainchore.PriorityMedium,
				DueDate: &initialDue,
				RecurrenceType: domainchore.RecurrenceNone,
				Status: test.initialStatus,
			}
			require.NoError(t, repos.Chores.Create(context.Background(), item))

			updatedDueDate := test.updatedDueDate
			if test.useInitialDueDate {
				updatedDueDate = initialDue.Format(time.RFC3339)
			}
			body, err := json.Marshal(map[string]any{
				"title": "Pulire il filtro",
				"priority": "medium",
				"due_date": updatedDueDate,
				"recurrence_type": "none",
			})
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodPut, "/chores/"+item.ID, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code)

			updated, err := repos.Chores.GetByID(context.Background(), item.ID)
			require.NoError(t, err)
			assert.Equal(t, test.wantStatus, updated.Status)
			if test.wantDueDate {
				require.NotNil(t, updated.DueDate)
				if test.useInitialDueDate {
					assert.True(t, updated.DueDate.Equal(initialDue))
				} else {
					expectedDueDate, parseErr := time.Parse(time.RFC3339, updatedDueDate)
					require.NoError(t, parseErr)
					assert.True(t, updated.DueDate.Equal(expectedDueDate))
				}
			} else {
				assert.Nil(t, updated.DueDate)
			}
		})
	}
}

func TestChoreHandler_UpdateRejectsInvalidDueDate(t *testing.T) {
	repos, bus := setupTestEnvironment(t)
	choreService := appchore.NewService(repos.Chores, bus)
	handler := handlers.NewChoreHandler(repos.Chores, choreService)
	r := chi.NewRouter()
	r.Put("/chores/{id}", handler.Update)

	initialDue := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	item := &domainchore.Chore{
		ID: "chore-invalid-due-date",
		Title: "Pulire il filtro",
		Priority: domainchore.PriorityMedium,
		DueDate: &initialDue,
		RecurrenceType: domainchore.RecurrenceNone,
		Status: domainchore.StatusOverdue,
	}
	require.NoError(t, repos.Chores.Create(context.Background(), item))

	body, err := json.Marshal(map[string]any{
		"title": "Pulire il filtro",
		"priority": "medium",
		"due_date": "2026-99-99T25:61:00Z",
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/chores/"+item.ID, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	unchanged, err := repos.Chores.GetByID(context.Background(), item.ID)
	require.NoError(t, err)
	assert.Equal(t, domainchore.StatusOverdue, unchanged.Status)
	assert.True(t, unchanged.DueDate.Equal(initialDue))
}

func TestChoreHandler_ExportICalIncludesRecurrenceInterval(t *testing.T) {
	repos, bus := setupTestEnvironment(t)
	choreService := appchore.NewService(repos.Chores, bus)
	handler := handlers.NewChoreHandler(repos.Chores, choreService)

	r := chi.NewRouter()
	r.Post("/chores", handler.Create)
	r.Get("/chores/calendar.ics", handler.ExportICal)

	createBody, err := json.Marshal(map[string]any{
		"title":           "Pulire i filtri",
		"priority":        "medium",
		"recurrence_type": "weekly",
		"recurrence_rule": "INTERVAL=2",
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/chores", bytes.NewReader(createBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code)

	req = httptest.NewRequest(http.MethodGet, "/chores/calendar.ics", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "RRULE:FREQ=WEEKLY;INTERVAL=2")
	assert.Contains(t, w.Header().Get("Content-Type"), "text/calendar")
}
