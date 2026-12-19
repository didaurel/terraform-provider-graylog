// grok_patterns.go - CRUD methods for Graylog grok patterns
//
// Unlike graylog_role (keyed by name), Graylog addresses grok patterns by an
// opaque server-assigned ID — confirmed via a real create/get/update/delete
// round trip. content_pack is always null for patterns created through this
// API (it's only set for patterns bundled via a content pack), so it's
// exposed as a plain read-only field, never sent on create/update.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// GrokPattern represents a Graylog grok pattern.
type GrokPattern struct {
	ID          string  `json:"id,omitempty"`
	Name        string  `json:"name"`
	Pattern     string  `json:"pattern"`
	ContentPack *string `json:"content_pack,omitempty"`
}

// GetGrokPattern retrieves a grok pattern by ID.
// Endpoint: GET /system/grok/{patternId}
func (c *GraylogClient) GetGrokPattern(ctx context.Context, id string) (*GrokPattern, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/grok/"+url.PathEscape(id), nil)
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

	var pattern GrokPattern
	if err := json.NewDecoder(resp.Body).Decode(&pattern); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &pattern, nil
}

// grokPatternsResponse is the envelope GET /system/grok returns.
type grokPatternsResponse struct {
	Patterns []GrokPattern `json:"patterns"`
}

// ListGrokPatterns retrieves every grok pattern (including Graylog's own
// built-in ones, e.g. MINUTE/BASE10NUM — confirmed empirically).
// Endpoint: GET /system/grok
func (c *GraylogClient) ListGrokPatterns(ctx context.Context) ([]GrokPattern, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/grok", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list grokPatternsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Patterns, nil
}

// GetGrokPatternByName finds a grok pattern by its name. Returns nil (no
// error) if none has that name. The "more than one match" branch is dead
// code in practice — confirmed empirically (2026-12-19, audit n°32's
// negative-path test) that Graylog enforces name uniqueness for grok
// patterns via a MongoDB unique index (idx_name_asc_unique): creating a
// second pattern with an existing name fails outright with a 500 "E11000
// duplicate key error" at create time, unlike stream/index_set titles
// which Graylog happily duplicates. Left in as defensive insurance in
// case that constraint is ever relaxed, not because it's reachable today.
func (c *GraylogClient) GetGrokPatternByName(ctx context.Context, name string) (*GrokPattern, error) {
	patterns, err := c.ListGrokPatterns(ctx)
	if err != nil {
		return nil, err
	}

	var matches []GrokPattern
	for i := range patterns {
		if patterns[i].Name == name {
			matches = append(matches, patterns[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d grok patterns match name %q, use id instead", len(matches), name)
	}
}

// CreateGrokPattern creates a new grok pattern.
// Endpoint: POST /system/grok
func (c *GraylogClient) CreateGrokPattern(ctx context.Context, pattern *GrokPattern) (*GrokPattern, error) {
	jsonData, err := json.Marshal(pattern)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/grok", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created GrokPattern
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// UpdateGrokPattern updates an existing grok pattern.
// Endpoint: PUT /system/grok/{patternId}
func (c *GraylogClient) UpdateGrokPattern(ctx context.Context, id string, pattern *GrokPattern) (*GrokPattern, error) {
	jsonData, err := json.Marshal(pattern)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/grok/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated GrokPattern
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteGrokPattern deletes a grok pattern.
// Endpoint: DELETE /system/grok/{patternId}
func (c *GraylogClient) DeleteGrokPattern(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/grok/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the pattern is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
