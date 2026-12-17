// lookup_data_adapters.go - CRUD methods for Graylog lookup table data
// adapters (one of three linked lookup-table concepts, alongside caches and
// tables themselves — see lookup_caches.go and lookup_tables.go).
//
// Config shape varies entirely by adapter type (csvfile, httpjsonpath, dns,
// whois, ...), same reasoning as graylog_input's "configuration" — no
// single fixed schema, exposed as a JSON string. Unlike inputs, there is NO
// equivalent of GET /system/inputs/types/{type} telling us which config
// keys are secret: GET /system/lookup/types/adapters returns a
// "default_config" with real field names/defaults (confirmed empirically —
// this is how the real snake_case field names for e.g. csvfile were
// discovered, since Graylog's own validation-error messages use misleading
// camelCase, same trap as event_definition's config), but no is_encrypted
// style metadata at all, and no masking of any kind on a GET response —
// Graylog echoes back whatever was written, in plain text, for every
// field. Since several adapter types plausibly carry credentials (API
// keys, LDAP bind passwords, ...) with no way to tell which ones from
// Graylog's side, the provider resource layer (not this file) offers a
// client-side-only secret_config split — see
// lookup_data_adapter_resource.go's top comment for how that's kept out of
// state despite Graylog itself having no awareness of it at all.
//
// PUT is a full replace of config, NOT a merge, for every type tested
// (confirmed empirically: omitting an already-set required config key from
// an update is rejected with "Missing required properties", not silently
// preserved).
//
// Addressable by ID or by name (confirmed: GET .../adapters/{id} and
// GET .../adapters/{name} both work) — this provider always uses ID.
//
// Deleting an adapter still referenced by a lookup table fails with a
// real 400 ("The adapter is still in use, cannot delete.") — not handled
// specially here; Terraform's own dependency graph (a lookup table
// resource references this one's id) already destroys in the correct
// order, same as any other provider/resource reference.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// DataAdapter represents a Graylog lookup table data adapter.
type DataAdapter struct {
	ID                    string                 `json:"id,omitempty"`
	Title                 string                 `json:"title"`
	Description           string                 `json:"description"`
	Name                  string                 `json:"name"`
	CustomErrorTTLEnabled bool                   `json:"custom_error_ttl_enabled"`
	CustomErrorTTL        *int64                 `json:"custom_error_ttl,omitempty"`
	CustomErrorTTLUnit    *string                `json:"custom_error_ttl_unit,omitempty"`
	ContentPack           *string                `json:"content_pack,omitempty"`
	Config                map[string]interface{} `json:"config"`
}

// GetDataAdapter retrieves a data adapter by ID.
// Endpoint: GET /system/lookup/adapters/{idOrName}
func (c *GraylogClient) GetDataAdapter(ctx context.Context, id string) (*DataAdapter, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/lookup/adapters/"+url.PathEscape(id), nil)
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

	var adapter DataAdapter
	if err := json.NewDecoder(resp.Body).Decode(&adapter); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &adapter, nil
}

// dataAdaptersResponse is the paginated envelope GET /system/lookup/adapters
// returns.
type dataAdaptersResponse struct {
	DataAdapters []DataAdapter `json:"data_adapters"`
}

// ListDataAdapters retrieves every data adapter (confirmed empirically to
// return everything on one page by default).
// Endpoint: GET /system/lookup/adapters
func (c *GraylogClient) ListDataAdapters(ctx context.Context) ([]DataAdapter, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/lookup/adapters", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list dataAdaptersResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.DataAdapters, nil
}

// GetDataAdapterByTitle finds a data adapter by its title. Returns nil
// (no error) if none has that title, and an error if more than one does
// — same non-unique-title reasoning as GetStreamByTitle/GetIndexSetByTitle.
func (c *GraylogClient) GetDataAdapterByTitle(ctx context.Context, title string) (*DataAdapter, error) {
	adapters, err := c.ListDataAdapters(ctx)
	if err != nil {
		return nil, err
	}

	var matches []DataAdapter
	for i := range adapters {
		if adapters[i].Title == title {
			matches = append(matches, adapters[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d data adapters match title %q, use id instead", len(matches), title)
	}
}

// CreateDataAdapter creates a new data adapter.
// Endpoint: POST /system/lookup/adapters
func (c *GraylogClient) CreateDataAdapter(ctx context.Context, adapter *DataAdapter) (*DataAdapter, error) {
	jsonData, err := json.Marshal(adapter)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/lookup/adapters", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created DataAdapter
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// UpdateDataAdapter updates an existing data adapter. Full replace (see
// package doc comment): config must include every required key for the
// adapter's type on every update, not just the ones changing.
// Endpoint: PUT /system/lookup/adapters/{idOrName}
func (c *GraylogClient) UpdateDataAdapter(ctx context.Context, id string, adapter *DataAdapter) (*DataAdapter, error) {
	jsonData, err := json.Marshal(adapter)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/lookup/adapters/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated DataAdapter
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteDataAdapter deletes a data adapter.
// Endpoint: DELETE /system/lookup/adapters/{idOrName}
func (c *GraylogClient) DeleteDataAdapter(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/lookup/adapters/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the adapter is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
