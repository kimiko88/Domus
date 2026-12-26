// Package handlers implements HTTP REST endpoints for the Domus Home Finance module.
package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	appFinance "github.com/domus-hub/domus/internal/application/finance"
	domainFinance "github.com/domus-hub/domus/internal/domain/finance"
	"github.com/go-chi/chi/v5"
)

// FinanceHandler handles HTTP requests for expenses, summaries, budgets, and savings insights.
type FinanceHandler struct {
	svc *appFinance.Service
}

// NewFinanceHandler creates a new FinanceHandler instance.
func NewFinanceHandler(svc *appFinance.Service) *FinanceHandler {
	return &FinanceHandler{svc: svc}
}

// List returns a list of expenses matching query filters.
func (h *FinanceHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter domainFinance.Filter

	if cat := q.Get("category"); cat != "" {
		c := domainFinance.Category(cat)
		filter.Category = &c
	}
	if subcat := q.Get("subcategory"); subcat != "" {
		sc := domainFinance.Subcategory(subcat)
		filter.Subcategory = &sc
	}
	if from := q.Get("from"); from != "" {
		if t, err := time.Parse(time.RFC3339, from); err == nil {
			filter.StartDate = &t
		} else if t, err := time.Parse("2006-01-02", from); err == nil {
			filter.StartDate = &t
		} else {
			writeError(w, http.StatusBadRequest, "INVALID_FILTER", "from must be an RFC3339 timestamp or YYYY-MM-DD date")
			return
		}
	}
	if to := q.Get("to"); to != "" {
		if t, err := time.Parse(time.RFC3339, to); err == nil {
			filter.EndDate = &t
		} else if t, err := time.Parse("2006-01-02", to); err == nil {
			filter.EndDate = &t
		} else {
			writeError(w, http.StatusBadRequest, "INVALID_FILTER", "to must be an RFC3339 timestamp or YYYY-MM-DD date")
			return
		}
	}
	if isFixed := q.Get("is_fixed"); isFixed != "" {
		b, err := strconv.ParseBool(isFixed)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_FILTER", "is_fixed must be true or false")
			return
		}
		filter.IsFixed = &b
	}
	if payer := q.Get("payer_user_id"); payer != "" {
		filter.PayerUserID = &payer
	}
	filter.Search = q.Get("q")

	page, paged, pageErr := parsePageRequest(q)
	if pageErr != nil {
		writePaginationError(w, pageErr)
		return
	}
	if paged {
		expenses, total, err := h.svc.ListExpensesPage(r.Context(), filter, page.PageSize, page.Offset())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		if expenses == nil { expenses = []*domainFinance.Expense{} }
		writeJSON(w, http.StatusOK, page.Response(expenses, total))
		return
	}

	// Preserve the legacy limit/offset contract for mobile and older clients.
	if lim := q.Get("limit"); lim != "" {
		if l, err := strconv.Atoi(lim); err == nil && l > 0 {
			filter.Limit = l
		}
	}
	if off := q.Get("offset"); off != "" {
		if o, err := strconv.Atoi(off); err == nil && o >= 0 {
			filter.Offset = o
		}
	}

	expenses, err := h.svc.ListExpenses(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if expenses == nil {
		expenses = []*domainFinance.Expense{}
	}
	writeJSON(w, http.StatusOK, expenses)
}

// Create handles creation of a new expense.
func (h *FinanceHandler) Create(w http.ResponseWriter, r *http.Request) {
	var exp domainFinance.Expense
	if err := json.NewDecoder(r.Body).Decode(&exp); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	if err := h.svc.CreateExpense(r.Context(), &exp); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, exp)
}

// Import accepts up to 100 expenses and reports per-record results.
func (h *FinanceHandler) Import(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var req struct {
		Expenses []*domainFinance.Expense `json:"expenses"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if len(req.Expenses) == 0 || len(req.Expenses) > 100 {
		writeError(w, http.StatusBadRequest, "INVALID_BATCH_SIZE", "expenses must contain between 1 and 100 records")
		return
	}
	result, err := h.svc.ImportExpenses(r.Context(), req.Expenses)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "IMPORT_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"created": result.Created, "created_count": len(result.Created),
		"updated_count": result.Updated, "skipped_count": result.Skipped, "failed": result.Failed, "failed_count": len(result.Failed),
	})
}

// GetByID returns a single expense by ID.
func (h *FinanceHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	exp, err := h.svc.GetExpenseByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Expense not found")
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// Update updates an existing expense.
func (h *FinanceHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var exp domainFinance.Expense
	if err := json.NewDecoder(r.Body).Decode(&exp); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	exp.ID = id

	if err := h.svc.UpdateExpense(r.Context(), &exp); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, exp)
}

// Delete removes an expense.
func (h *FinanceHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteExpense(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Expense not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

// GetSummary returns KPIs, category breakdown, 12-month trends, and smart savings insights.
func (h *FinanceHandler) GetSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	period := q.Get("period")
	if period == "" {
		period = "month"
	}

	refDate := time.Now()
	if d := q.Get("date"); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			refDate = t
		} else if t, err := time.Parse(time.RFC3339, d); err == nil {
			refDate = t
		}
	}

	summary, err := h.svc.GetSummary(r.Context(), period, refDate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, summary)
}

// SetBudget sets or updates monthly budget targets.
func (h *FinanceHandler) SetBudget(w http.ResponseWriter, r *http.Request) {
	var b domainFinance.BudgetTarget
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	if err := h.svc.SetBudget(r.Context(), &b); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, b)
}

// ListBudgets returns the list of budgets for a given month.
func (h *FinanceHandler) ListBudgets(w http.ResponseWriter, r *http.Request) {
	monthYear := r.URL.Query().Get("month_year")
	var budgets []*domainFinance.BudgetTarget
	var err error
	if monthYear == "all" { budgets, err = h.svc.ListAllBudgets(r.Context()) } else { budgets, err = h.svc.ListBudgets(r.Context(), monthYear) }
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if budgets == nil {
		budgets = []*domainFinance.BudgetTarget{}
	}
	writeJSON(w, http.StatusOK, budgets)
}

// DeleteBudget removes a saved budget target.
func (h *FinanceHandler) DeleteBudget(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteBudget(r.Context(), id); err != nil {
		if errors.Is(err, domainFinance.ErrBudgetNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "budget target not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetInsights returns automated smart savings tips.
func (h *FinanceHandler) GetInsights(w http.ResponseWriter, r *http.Request) {
	insights, err := h.svc.GenerateSavingsInsights(r.Context(), time.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if insights == nil {
		insights = []domainFinance.SavingsInsight{}
	}
	writeJSON(w, http.StatusOK, insights)
}
