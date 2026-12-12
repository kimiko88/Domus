package handlers

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// pageRequest describes a bounded, one-based page requested by the web UI.
// The supported sizes are deliberately small so a caller cannot accidentally
// transfer an entire household archive in one request.
type pageRequest struct {
	Page     int
	PageSize int
}

func parsePageRequest(q url.Values) (pageRequest, bool, error) {
	_, hasPage := q["page"]
	_, hasPageSize := q["page_size"]
	if !hasPage && !hasPageSize {
		return pageRequest{}, false, nil
	}

	result := pageRequest{Page: 1, PageSize: 25}
	if raw := q.Get("page"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return pageRequest{}, true, fmt.Errorf("page must be a positive integer")
		}
		result.Page = value
	}
	if raw := q.Get("page_size"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || (value != 10 && value != 25 && value != 100) {
			return pageRequest{}, true, fmt.Errorf("page_size must be 10, 25, or 100")
		}
		result.PageSize = value
	}
	if result.Page > 1_000_000 {
		return pageRequest{}, true, fmt.Errorf("page is out of range")
	}
	return result, true, nil
}

func (p pageRequest) Offset() int {
	return (p.Page - 1) * p.PageSize
}

func (p pageRequest) Response(items any, total int) map[string]any {
	totalPages := 0
	if total > 0 {
		totalPages = (total + p.PageSize - 1) / p.PageSize
	}
	return map[string]any{
		"items":       items,
		"total":       total,
		"page":        p.Page,
		"page_size":   p.PageSize,
		"total_pages": totalPages,
	}
}

func writePaginationError(w http.ResponseWriter, err error) {
	writeError(w, http.StatusBadRequest, "INVALID_PAGINATION", err.Error())
}
