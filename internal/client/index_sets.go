// index_sets.go - CRUD methods for Graylog index sets
//
// Graylog supports several rotation/retention strategy implementations
// (time-based, size-based, time-size-optimizing, ...), each with its own
// nested config shape and a pair of Java class name strings. Supporting all
// of them is a lot of surface for a v1 — this provider only manages the
// combination actually used across this Graylog instance's index sets
// (confirmed via a real GET /system/indices/index_sets): rotation via
// TimeBasedSizeOptimizingStrategy, retention via DeletionRetentionStrategy.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Rotation/retention strategy class names. These are fixed Java class
// names Graylog's REST API expects verbatim — not configurable per index
// set by this provider (see package doc comment above).
const (
	RotationStrategyClass  = "org.graylog2.indexer.rotation.strategies.TimeBasedSizeOptimizingStrategy"
	rotationStrategyType   = "org.graylog2.indexer.rotation.strategies.TimeBasedSizeOptimizingStrategyConfig"
	RetentionStrategyClass = "org.graylog2.indexer.retention.strategies.DeletionRetentionStrategy"
	retentionStrategyType  = "org.graylog2.indexer.retention.strategies.DeletionRetentionStrategyConfig"
)

// indexSetRotationStrategy is the nested rotation config Graylog expects.
// index_lifetime_min/max are ISO 8601 durations (e.g. "P30D").
type indexSetRotationStrategy struct {
	Type             string `json:"type"`
	IndexLifetimeMin string `json:"index_lifetime_min"`
	IndexLifetimeMax string `json:"index_lifetime_max"`
}

// indexSetRetentionStrategy is the nested retention config Graylog expects.
type indexSetRetentionStrategy struct {
	Type               string `json:"type"`
	MaxNumberOfIndices int64  `json:"max_number_of_indices"`
}

// IndexSet represents a Graylog index set.
//
// field_type_refresh_interval and writable are required by the create API
// (confirmed via a real 400 "Missing required properties" error when they
// were omitted) but aren't exposed as user-configurable attributes — they
// are set to Graylog's own defaults (5000ms, true) by NewIndexSet, same as
// every index set already present on this instance.
type IndexSet struct {
	ID                              string `json:"id,omitempty"`
	Title                           string `json:"title"`
	Description                     string `json:"description,omitempty"`
	IndexPrefix                     string `json:"index_prefix"`
	Shards                          int64  `json:"shards"`
	Replicas                        int64  `json:"replicas"`
	IndexAnalyzer                   string `json:"index_analyzer"`
	FieldTypeRefreshInterval        int64  `json:"field_type_refresh_interval"`
	IndexOptimizationMaxNumSegments int64  `json:"index_optimization_max_num_segments"`
	IndexOptimizationDisabled       bool   `json:"index_optimization_disabled"`
	Writable                        bool   `json:"writable"`

	RotationStrategyClass  string                    `json:"rotation_strategy_class"`
	RotationStrategy       indexSetRotationStrategy  `json:"rotation_strategy"`
	RetentionStrategyClass string                    `json:"retention_strategy_class"`
	RetentionStrategy      indexSetRetentionStrategy `json:"retention_strategy"`

	// Read-only, set by Graylog
	CreationDate string `json:"creation_date,omitempty"`
	CanBeDefault bool   `json:"can_be_default,omitempty"`
	Default      bool   `json:"default,omitempty"`
}

// NewIndexSet builds an IndexSet with the fixed strategy classes and
// server-matching defaults for the fields Graylog requires but this
// provider doesn't expose (see IndexSet doc comment).
func NewIndexSet(title, description, indexPrefix string, shards, replicas int64, indexAnalyzer, rotationMin, rotationMax string, maxNumberOfIndices int64) *IndexSet {
	return &IndexSet{
		Title:                           title,
		Description:                     description,
		IndexPrefix:                     indexPrefix,
		Shards:                          shards,
		Replicas:                        replicas,
		IndexAnalyzer:                   indexAnalyzer,
		FieldTypeRefreshInterval:        5000,
		IndexOptimizationMaxNumSegments: 1,
		IndexOptimizationDisabled:       false,
		Writable:                        true,
		RotationStrategyClass:           RotationStrategyClass,
		RotationStrategy: indexSetRotationStrategy{
			Type:             rotationStrategyType,
			IndexLifetimeMin: rotationMin,
			IndexLifetimeMax: rotationMax,
		},
		RetentionStrategyClass: RetentionStrategyClass,
		RetentionStrategy: indexSetRetentionStrategy{
			Type:               retentionStrategyType,
			MaxNumberOfIndices: maxNumberOfIndices,
		},
	}
}

// indexSetsResponse is the envelope returned by the list endpoint
type indexSetsResponse struct {
	IndexSets []IndexSet `json:"index_sets"`
	Total     int        `json:"total"`
}

// ListIndexSets retrieves every index set — used to look one up by title,
// since Graylog addresses index sets by their opaque ID, not by title.
// Endpoint: GET /system/indices/index_sets
func (c *GraylogClient) ListIndexSets(ctx context.Context) ([]IndexSet, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/indices/index_sets", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list indexSetsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.IndexSets, nil
}

// GetIndexSetByTitle finds an index set by its title. Returns nil (no
// error) if no index set has that title, and an error if more than one
// does — Graylog does not enforce index set titles to be unique, so
// silently returning the first match would risk wiring a data source
// consumer to the wrong index set's ID without any indication something's
// off.
func (c *GraylogClient) GetIndexSetByTitle(ctx context.Context, title string) (*IndexSet, error) {
	indexSets, err := c.ListIndexSets(ctx)
	if err != nil {
		return nil, err
	}

	var matches []IndexSet
	for i := range indexSets {
		if indexSets[i].Title == title {
			matches = append(matches, indexSets[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d index sets match title %q, use id instead", len(matches), title)
	}
}

// GetIndexSet retrieves an index set by ID
// Endpoint: GET /system/indices/index_sets/{id}
func (c *GraylogClient) GetIndexSet(ctx context.Context, id string) (*IndexSet, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/indices/index_sets/"+url.PathEscape(id), nil)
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

	var indexSet IndexSet
	if err := json.NewDecoder(resp.Body).Decode(&indexSet); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &indexSet, nil
}

// CreateIndexSet creates a new index set
// Endpoint: POST /system/indices/index_sets
func (c *GraylogClient) CreateIndexSet(ctx context.Context, indexSet *IndexSet) (*IndexSet, error) {
	jsonData, err := json.Marshal(indexSet)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/indices/index_sets", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created IndexSet
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// UpdateIndexSet updates an existing index set
// Endpoint: PUT /system/indices/index_sets/{id}
func (c *GraylogClient) UpdateIndexSet(ctx context.Context, id string, indexSet *IndexSet) (*IndexSet, error) {
	jsonData, err := json.Marshal(indexSet)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/indices/index_sets/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated IndexSet
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteIndexSet deletes an index set.
//
// deleteIndices controls whether the underlying Elasticsearch/OpenSearch
// indices are also removed (confirmed against a real test index set: 204
// No Content either way). This is a caller-provided choice, not hardcoded:
// deleting an index set is also what happens on a RequiresReplace (e.g.
// changing index_prefix), and silently wiping log data on every such
// replace would be a bad default — see delete_indices_on_destroy on
// graylog_index_set.
// Endpoint: DELETE /system/indices/index_sets/{id}?delete_indices={bool}
func (c *GraylogClient) DeleteIndexSet(ctx context.Context, id string, deleteIndices bool) error {
	path := fmt.Sprintf("/system/indices/index_sets/%s?delete_indices=%t", url.PathEscape(id), deleteIndices)
	resp, err := c.do(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the index set is already gone — treat as success (see
	// DeleteInput for why). Holds even with deleteIndices=true: if the
	// index set itself is already gone, there is nothing left to delete
	// either way.
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
