// lookup_tables.go - CRUD methods for Graylog lookup tables, which tie one
// data adapter and one cache together (see lookup_data_adapters.go and
// lookup_caches.go). Unlike those two, there is no "config" here — just
// references (cache_id, data_adapter_id) and the default fallback values
// returned when a lookup key isn't found.
//
// Unlike adapters/caches, GET /system/lookup/tables/{id} does NOT return a
// bare single object — confirmed empirically (a real failing acceptance
// test traced back to this): it returns the same paginated LIST envelope
// as GET /system/lookup/tables with no id, just pre-filtered to the one
// matching entry (`{"lookup_tables":[{...}], "caches":{}, ...}`). Decoding
// that envelope directly into a flat LookupTable silently left every field
// at its Go zero value — no error, since Go's json.Unmarshal doesn't
// complain about unmatched keys — which is the "Provider produced
// inconsistent result" class of bug, just well-hidden here since several
// fields coincidentally share their zero value with their real one
// (content_pack: nil either way; default_single_value/default_multi_value:
// "" either way). GetLookupTable below unwraps that envelope explicitly.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// LookupTable represents a Graylog lookup table.
type LookupTable struct {
	ID                     string  `json:"id,omitempty"`
	Title                  string  `json:"title"`
	Description            string  `json:"description"`
	Name                   string  `json:"name"`
	CacheID                string  `json:"cache_id"`
	DataAdapterID          string  `json:"data_adapter_id"`
	ContentPack            *string `json:"content_pack,omitempty"`
	DefaultSingleValue     string  `json:"default_single_value"`
	DefaultSingleValueType string  `json:"default_single_value_type"`
	DefaultMultiValue      string  `json:"default_multi_value"`
	DefaultMultiValueType  string  `json:"default_multi_value_type"`
}

// lookupTablesResponse is the paginated envelope GET /system/lookup/tables
// (with or without an id/name in the path — see package doc comment)
// actually returns.
type lookupTablesResponse struct {
	LookupTables []LookupTable `json:"lookup_tables"`
}

// GetLookupTable retrieves a lookup table by ID. See package doc comment
// for why this unwraps a list envelope instead of decoding a bare object.
// Endpoint: GET /system/lookup/tables/{idOrName}
func (c *GraylogClient) GetLookupTable(ctx context.Context, id string) (*LookupTable, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/lookup/tables/"+url.PathEscape(id), nil)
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

	var list lookupTablesResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	if len(list.LookupTables) == 0 {
		return nil, nil
	}
	return &list.LookupTables[0], nil
}

// ListLookupTables retrieves every lookup table (same paginated envelope
// as GetLookupTable — confirmed empirically to return everything on one
// page by default, same assumption GetLookupTable already relies on).
// Endpoint: GET /system/lookup/tables
func (c *GraylogClient) ListLookupTables(ctx context.Context) ([]LookupTable, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/lookup/tables", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list lookupTablesResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.LookupTables, nil
}

// GetLookupTableByTitle finds a lookup table by its title. Returns nil
// (no error) if none has that title, and an error if more than one does
// — same non-unique-title reasoning as GetStreamByTitle/GetIndexSetByTitle.
func (c *GraylogClient) GetLookupTableByTitle(ctx context.Context, title string) (*LookupTable, error) {
	tables, err := c.ListLookupTables(ctx)
	if err != nil {
		return nil, err
	}

	var matches []LookupTable
	for i := range tables {
		if tables[i].Title == title {
			matches = append(matches, tables[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d lookup tables match title %q, use id instead", len(matches), title)
	}
}

// CreateLookupTable creates a new lookup table.
// Endpoint: POST /system/lookup/tables
func (c *GraylogClient) CreateLookupTable(ctx context.Context, table *LookupTable) (*LookupTable, error) {
	jsonData, err := json.Marshal(table)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/lookup/tables", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created LookupTable
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// UpdateLookupTable updates an existing lookup table.
// Endpoint: PUT /system/lookup/tables/{idOrName}
func (c *GraylogClient) UpdateLookupTable(ctx context.Context, id string, table *LookupTable) (*LookupTable, error) {
	jsonData, err := json.Marshal(table)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/lookup/tables/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated LookupTable
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteLookupTable deletes a lookup table.
// Endpoint: DELETE /system/lookup/tables/{idOrName}
func (c *GraylogClient) DeleteLookupTable(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/lookup/tables/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the table is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
