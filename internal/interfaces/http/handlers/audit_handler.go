// Package handlers provides the audit log HTTP endpoint.
package handlers

import (
	"net/http"
	"strconv"

	"github.com/domus-hub/domus/internal/domain/audit"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
)

// AuditHandler serves audit log entries to authenticated administrators.
type AuditHandler struct {
	repo audit.Repository
}

// NewAuditHandler constructs an AuditHandler.
func NewAuditHandler(repo audit.Repository) *AuditHandler {
	return &AuditHandler{repo: repo}
}

// ServeHTTP handles GET /api/v1/audit
// Query params:
//
//	limit int  (default 50, max 500)
func (h *AuditHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if domusmw.GetUser(r.Context()) == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	q := r.URL.Query()
	page, paged, pageErr := parsePageRequest(q)
	if pageErr != nil {
		writePaginationError(w, pageErr)
		return
	}
	if paged {
		var entries []*audit.Entry
		var total int
		var err error
		if repo, ok := h.repo.(audit.PagedRepository); ok {
			entries, total, err = repo.ListPage(r.Context(), page.PageSize, page.Offset())
		} else {
			// Compatibility fallback for repositories without the optional page API.
			all, listErr := h.repo.List(r.Context(), page.Offset()+page.PageSize)
			err = listErr
			total = len(all)
			start := page.Offset()
			if start > total { start = total }
			end := start + page.PageSize
			if end > total { end = total }
			entries = all[start:end]
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to retrieve audit log")
			return
		}
		if entries == nil { entries = []*audit.Entry{} }
		response := page.Response(entries, total)
		delete(response, "items")
		response["entries"] = entries
		writeJSON(w, http.StatusOK, response)
		return
	}

	// Preserve the legacy limit-only response for existing clients.
	limit := 50
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			if n > 500 { n = 500 }
			limit = n
		}
	}
	entries, err := h.repo.List(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to retrieve audit log")
		return
	}
	if entries == nil { entries = []*audit.Entry{} }
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"total": len(entries),
	})
}
