// extractors.go - CRUD methods for Graylog input extractors
//
// Same read/write field name asymmetry as inputs: the write request uses
// "extractor_type", but GET/the full object returns it as "type" —
// confirmed empirically. Unlike CreateInput, PUT here returns the full
// updated object directly (200, confirmed empirically), no extra GET
// needed.
//
// extractor_config and converters are generic JSON (see Extractor's doc
// comment) for the same reason as graylog_input's configuration: their
// shape is entirely specific to the extractor type (regex vs grok vs
// JSON vs substring share nothing).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Extractor represents a Graylog input extractor, as returned by GET (and
// by PUT, which returns the full object directly).
type Extractor struct {
	ID              string                   `json:"id,omitempty"`
	Title           string                   `json:"title"`
	Type            string                   `json:"type,omitempty"`
	CursorStrategy  string                   `json:"cursor_strategy"`
	SourceField     string                   `json:"source_field"`
	TargetField     string                   `json:"target_field,omitempty"`
	ExtractorConfig map[string]interface{}   `json:"extractor_config"`
	Converters      []map[string]interface{} `json:"converters"`
	ConditionType   string                   `json:"condition_type"`
	ConditionValue  string                   `json:"condition_value,omitempty"`
	Order           int64                    `json:"order,omitempty"`
}

// ExtractorWriteRequest is the body shape for POST/PUT (see package doc
// comment for the extractor_type/type field name asymmetry).
type ExtractorWriteRequest struct {
	Title           string                   `json:"title"`
	ExtractorType   string                   `json:"extractor_type"`
	CursorStrategy  string                   `json:"cursor_strategy"`
	SourceField     string                   `json:"source_field"`
	TargetField     string                   `json:"target_field"`
	ExtractorConfig map[string]interface{}   `json:"extractor_config"`
	Converters      []map[string]interface{} `json:"converters"`
	ConditionType   string                   `json:"condition_type"`
	ConditionValue  string                   `json:"condition_value"`
}

// extractorCreateResponse is all POST returns (unlike PUT, which returns
// the full object).
type extractorCreateResponse struct {
	ExtractorID string `json:"extractor_id"`
}

func extractorPath(inputID, extractorID string) string {
	return fmt.Sprintf("/system/inputs/%s/extractors/%s", url.PathEscape(inputID), url.PathEscape(extractorID))
}

// extractorsResponse wraps the GET .../extractors list response shape
// (confirmed empirically, 2026-12-17) — bare Extractor-shaped objects
// (plus several fields this provider doesn't model, like creator_user_id/
// metrics, harmlessly ignored by json.Unmarshal), under "extractors".
type extractorsResponse struct {
	Extractors []Extractor `json:"extractors"`
}

// ListExtractors retrieves every extractor on an input.
// Endpoint: GET /system/inputs/{inputID}/extractors
func (c *GraylogClient) ListExtractors(ctx context.Context, inputID string) ([]Extractor, error) {
	path := fmt.Sprintf("/system/inputs/%s/extractors", url.PathEscape(inputID))
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list extractorsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Extractors, nil
}

// GetExtractorByTitle finds a single extractor on an input by title.
// Graylog does not enforce extractor title uniqueness, so this errors on
// more than one match — same pattern as GetStreamByTitle.
func (c *GraylogClient) GetExtractorByTitle(ctx context.Context, inputID, title string) (*Extractor, error) {
	extractors, err := c.ListExtractors(ctx, inputID)
	if err != nil {
		return nil, err
	}

	var matches []Extractor
	for i := range extractors {
		if extractors[i].Title == title {
			matches = append(matches, extractors[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d extractors on input %s match title %q, use id instead", len(matches), inputID, title)
	}
}

// GetExtractor retrieves a single extractor on an input.
// Endpoint: GET /system/inputs/{inputID}/extractors/{extractorID}
func (c *GraylogClient) GetExtractor(ctx context.Context, inputID, extractorID string) (*Extractor, error) {
	resp, err := c.do(ctx, http.MethodGet, extractorPath(inputID, extractorID), nil)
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

	var extractor Extractor
	if err := json.NewDecoder(resp.Body).Decode(&extractor); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &extractor, nil
}

// CreateExtractor creates a new extractor on an input and returns the
// full object (the create response only contains the new ID).
// Endpoint: POST /system/inputs/{inputID}/extractors
func (c *GraylogClient) CreateExtractor(ctx context.Context, inputID string, req *ExtractorWriteRequest) (*Extractor, error) {
	jsonData, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	path := fmt.Sprintf("/system/inputs/%s/extractors", url.PathEscape(inputID))
	resp, err := c.do(ctx, http.MethodPost, path, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created extractorCreateResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}

	return c.GetExtractor(ctx, inputID, created.ExtractorID)
}

// UpdateExtractor updates an existing extractor and returns the full
// updated object directly — confirmed empirically, no extra GET needed
// (unlike CreateExtractor).
// Endpoint: PUT /system/inputs/{inputID}/extractors/{extractorID}
func (c *GraylogClient) UpdateExtractor(ctx context.Context, inputID, extractorID string, req *ExtractorWriteRequest) (*Extractor, error) {
	jsonData, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, extractorPath(inputID, extractorID), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated Extractor
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteExtractor deletes an extractor from an input.
// Endpoint: DELETE /system/inputs/{inputID}/extractors/{extractorID}
func (c *GraylogClient) DeleteExtractor(ctx context.Context, inputID, extractorID string) error {
	resp, err := c.do(ctx, http.MethodDelete, extractorPath(inputID, extractorID), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the extractor (or its parent input) is already gone —
	// treat as success (see DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
