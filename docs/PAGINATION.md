# Server-side pagination contract

This document describes the paged list contract added to Domus for large household collections. It is an API/developer reference; the user-facing controls are documented in the localized quick-start guides.

## Request parameters

A list endpoint enters paged mode when either page or page_size is present in the query string.

| Parameter | Default | Accepted values |
|---|---:|---|
| page | 1 | Positive integer, maximum 1,000,000 |
| page_size | 25 | 10, 25 or 100 |

If only one parameter is supplied, the other uses its default. Invalid values return HTTP 400 with error code INVALID_PAGINATION. The server calculates the zero-based database offset as (page - 1) * page_size.

## Endpoints

| Endpoint | Paged response | Supported list filters |
|---|---|---|
| GET /api/v1/pantry/items | items | category, location, q |
| GET /api/v1/recipes | items | category, q, repeated or comma-separated exclude_allergen, ids, cookable=true/false |
| GET /api/v1/medicines | items | location, q, status (expired, expiring_7d, expiring_30d, cold_chain, low_stock) |
| GET /api/v1/chores | items | status, user_id, area_id, from, before |
| GET /api/v1/finance/expenses | items | category, subcategory, from, to, is_fixed, payer_user_id, q |
| GET /api/v1/audit | entries | no additional paged filters |

Dates for the chores from and before filters use YYYY-MM-DD. Finance from and to accept an RFC3339 timestamp or YYYY-MM-DD. Recipe ids accepts repeated values or comma-separated IDs; at most 900 IDs may be supplied. The recipe cookable filter must be true or false.

## Response envelope

For pantry items, recipes, medicines, chores and expenses:

    {
      "items": [],
      "total": 0,
      "page": 1,
      "page_size": 25,
      "total_pages": 0
    }

For audit records the property is named entries instead of items:

    {
      "entries": [],
      "total": 0,
      "page": 1,
      "page_size": 25,
      "total_pages": 0
    }

total is the number of matching records after filters and before pagination. total_pages is zero when total is zero; otherwise it is the ceiling of total / page_size.

## Backward compatibility

Requests that omit both page and page_size keep the legacy response shape for existing clients. In that mode, existing list and legacy limit/offset behavior is preserved where applicable. Do not mix the page contract with legacy pagination parameters in new clients.

The SQLite repositories implement bounded page queries for the supported collections. Optional repository interfaces preserve compatibility with older or test repositories; those fallback implementations can materialize more records before slicing and should not be treated as equivalent database-level pagination.

The shared shopping-list endpoint is not part of this pagination change. Audit access remains restricted to authenticated administrators.
