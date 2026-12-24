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
	"context"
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
	list, err := doJSON[lookupTablesResponse](ctx, c, http.MethodGet, "/system/lookup/tables/"+url.PathEscape(id), nil, notFoundIsNil())
	if err != nil || list == nil || len(list.LookupTables) == 0 {
		return nil, err
	}
	return &list.LookupTables[0], nil
}

// ListLookupTables retrieves every lookup table, walking every page (see
// pagination.go's doc comment — this endpoint defaults to 50 per page).
// Endpoint: GET /system/lookup/tables
func (c *GraylogClient) ListLookupTables(ctx context.Context) ([]LookupTable, error) {
	return listAllPages[LookupTable](ctx, c, "/system/lookup/tables", "lookup_tables")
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
	return doJSON[LookupTable](ctx, c, http.MethodPost, "/system/lookup/tables", table, accept(http.StatusCreated, http.StatusOK))
}

// UpdateLookupTable updates an existing lookup table.
// Endpoint: PUT /system/lookup/tables/{idOrName}
func (c *GraylogClient) UpdateLookupTable(ctx context.Context, id string, table *LookupTable) (*LookupTable, error) {
	return doJSON[LookupTable](ctx, c, http.MethodPut, "/system/lookup/tables/"+url.PathEscape(id), table)
}

// DeleteLookupTable deletes a lookup table.
// Endpoint: DELETE /system/lookup/tables/{idOrName}
func (c *GraylogClient) DeleteLookupTable(ctx context.Context, id string) error {
	// A 404 means the table is already gone — treat as success (see
	// DeleteInput for why).
	return c.doNoContent(ctx, http.MethodDelete, "/system/lookup/tables/"+url.PathEscape(id), nil,
		accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}
