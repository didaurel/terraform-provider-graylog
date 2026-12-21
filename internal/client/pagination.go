// pagination.go - shared helper for Graylog's paginated list endpoints.
//
// Confirmed empirically (2026-12-18) against /events/definitions,
// /events/notifications, /system/lookup/tables, /system/lookup/caches,
// /system/lookup/adapters and /system/authentication/services/backends:
// all six default to per_page=50 when the query param is omitted, and all
// six honor explicit "page"/"per_page" query params (a per_page=1 request
// echoes back "per_page":1 with exactly one item in the array). A title
// search that only reads the first page can therefore silently miss a
// match (false "not found") or an ambiguous duplicate (missed "use id
// instead" error) past the 50th item — this previously affected every
// Get*ByTitle built on top of these six endpoints.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// listAllPages walks every page of one of Graylog's paginated list
// endpoints and returns every item, regardless of total count. itemsKey is
// the JSON key holding the item array for that endpoint (e.g.
// "event_definitions", "notifications", "backends").
func listAllPages[T any](ctx context.Context, c *GraylogClient, path, itemsKey string) ([]T, error) {
	const perPage = 100

	var all []T
	for page := 1; ; page++ {
		resp, err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?page=%d&per_page=%d", path, page, perPage), nil)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode != http.StatusOK {
			err := apiError(resp)
			resp.Body.Close()
			return nil, err
		}

		var raw map[string]json.RawMessage
		decodeErr := json.NewDecoder(resp.Body).Decode(&raw)
		resp.Body.Close()
		if decodeErr != nil {
			return nil, fmt.Errorf("error decoding JSON: %w", decodeErr)
		}

		var total int
		if err := json.Unmarshal(raw["total"], &total); err != nil {
			return nil, fmt.Errorf("error decoding total: %w", err)
		}

		rawItems, ok := raw[itemsKey]
		if !ok {
			return nil, fmt.Errorf("response has no %q key — expected item array", itemsKey)
		}
		var items []T
		if err := json.Unmarshal(rawItems, &items); err != nil {
			return nil, fmt.Errorf("error decoding %s: %w", itemsKey, err)
		}
		all = append(all, items...)

		if len(items) == 0 || len(all) >= total {
			return all, nil
		}
	}
}
