// lookup_caches.go - CRUD methods for Graylog lookup table caches (see
// lookup_data_adapters.go's doc comment for the shared empirical findings:
// config shape varies by type with no secret-field metadata, PUT is a full
// replace, addressable by ID or name).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Cache represents a Graylog lookup table cache.
type Cache struct {
	ID          string                 `json:"id,omitempty"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Name        string                 `json:"name"`
	ContentPack *string                `json:"content_pack,omitempty"`
	Config      map[string]interface{} `json:"config"`
}

// GetCache retrieves a cache by ID.
// Endpoint: GET /system/lookup/caches/{idOrName}
func (c *GraylogClient) GetCache(ctx context.Context, id string) (*Cache, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/lookup/caches/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var cache Cache
	if err := json.NewDecoder(resp.Body).Decode(&cache); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &cache, nil
}

// cachesResponse is the paginated envelope GET /system/lookup/caches returns.
type cachesResponse struct {
	Caches []Cache `json:"caches"`
}

// ListCaches retrieves every cache (confirmed empirically to return
// everything on one page by default).
// Endpoint: GET /system/lookup/caches
func (c *GraylogClient) ListCaches(ctx context.Context) ([]Cache, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/lookup/caches", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list cachesResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Caches, nil
}

// GetCacheByTitle finds a cache by its title. Returns nil (no error) if
// none has that title, and an error if more than one does — same
// non-unique-title reasoning as GetStreamByTitle/GetIndexSetByTitle.
func (c *GraylogClient) GetCacheByTitle(ctx context.Context, title string) (*Cache, error) {
	caches, err := c.ListCaches(ctx)
	if err != nil {
		return nil, err
	}

	var matches []Cache
	for i := range caches {
		if caches[i].Title == title {
			matches = append(matches, caches[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d caches match title %q, use id instead", len(matches), title)
	}
}

// CreateCache creates a new cache.
// Endpoint: POST /system/lookup/caches
func (c *GraylogClient) CreateCache(ctx context.Context, cache *Cache) (*Cache, error) {
	jsonData, err := json.Marshal(cache)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/lookup/caches", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created Cache
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// UpdateCache updates an existing cache. Full replace: config must include
// every required key for the cache's type on every update.
// Endpoint: PUT /system/lookup/caches/{idOrName}
func (c *GraylogClient) UpdateCache(ctx context.Context, id string, cache *Cache) (*Cache, error) {
	jsonData, err := json.Marshal(cache)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/lookup/caches/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated Cache
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteCache deletes a cache.
// Endpoint: DELETE /system/lookup/caches/{idOrName}
func (c *GraylogClient) DeleteCache(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/lookup/caches/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the cache is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
