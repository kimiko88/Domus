package handlers

import (
	"net/url"
	"testing"
)

func TestParsePageRequest(t *testing.T) {
	t.Run("legacy request remains unpaginated", func(t *testing.T) {
		page, enabled, err := parsePageRequest(url.Values{})
		if err != nil || enabled || page.Page != 0 || page.PageSize != 0 {
			t.Fatalf("unexpected legacy parse result: page=%+v enabled=%v err=%v", page, enabled, err)
		}
	})

	t.Run("defaults to page one and twenty five rows", func(t *testing.T) {
		page, enabled, err := parsePageRequest(url.Values{"page": {"1"}})
		if err != nil || !enabled {
			t.Fatalf("expected enabled pagination, got page=%+v enabled=%v err=%v", page, enabled, err)
		}
		if page.Page != 1 || page.PageSize != 25 || page.Offset() != 0 {
			t.Fatalf("unexpected defaults: %+v", page)
		}
	})

	t.Run("accepts only supported page sizes", func(t *testing.T) {
		for _, size := range []string{"10", "25", "100"} {
			page, enabled, err := parsePageRequest(url.Values{"page_size": {size}})
			if err != nil || !enabled || page.PageSize == 0 {
				t.Fatalf("page size %s rejected: page=%+v enabled=%v err=%v", size, page, enabled, err)
			}
		}
		for _, size := range []string{"0", "20", "101", "all", "-1"} {
			if _, _, err := parsePageRequest(url.Values{"page_size": {size}}); err == nil {
				t.Fatalf("expected page size %s to be rejected", size)
			}
		}
	})

	t.Run("computes offset and response metadata", func(t *testing.T) {
		page, _, err := parsePageRequest(url.Values{"page": {"3"}, "page_size": {"10"}})
		if err != nil {
			t.Fatal(err)
		}
		if page.Offset() != 20 {
			t.Fatalf("expected offset 20, got %d", page.Offset())
		}
		response := page.Response([]string{"item"}, 21)
		if response["total_pages"] != 3 || response["page"] != 3 || response["page_size"] != 10 {
			t.Fatalf("unexpected response metadata: %#v", response)
		}
	})
}
