// index_sets.go - CRUD methods for Graylog index sets
//
// An index set picks one rotation strategy (when to start a new index) and
// one retention strategy (what to do with the oldest index once there are
// too many). Each is sent as a Java class name plus a nested config whose
// "type" is that class name + "Config", and whose fields depend on the
// strategy (RotationStrategyConfig/RetentionStrategyConfig implementations
// in org.graylog2.indexer.{rotation,retention}.strategies, 7.x).
//
// Alternatively, an index set uses data tiering (use_legacy_rotation =
// false plus a data_tiering config): Graylog then rotates and deletes
// indices from the data tiering lifetimes and ignores the strategies,
// which become optional (IndexSetValidator, 7.x). Graylog's own index set
// templates create data tiering index sets that still carry strategies;
// SetDataTiering sends none.
package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
)

// Rotation strategy names, as Graylog's own server configuration
// (rotation_strategy, enabled_index_rotation_strategies) spells them.
const (
	RotationTimeSizeOptimizing = "time-size-optimizing"
	RotationCount              = "count"
	RotationSize               = "size"
	RotationTime               = "time"
)

// Retention strategy names, as Graylog's own server configuration
// (retention_strategy, disabled_retention_strategies) spells them.
const (
	RetentionDelete = "delete"
	RetentionClose  = "close"
	RetentionNone   = "none"
)

const (
	rotationPackage  = "org.graylog2.indexer.rotation.strategies."
	retentionPackage = "org.graylog2.indexer.retention.strategies."
)

var rotationClasses = map[string]string{
	RotationTimeSizeOptimizing: rotationPackage + "TimeBasedSizeOptimizingStrategy",
	RotationCount:              rotationPackage + "MessageCountRotationStrategy",
	RotationSize:               rotationPackage + "SizeBasedRotationStrategy",
	RotationTime:               rotationPackage + "TimeBasedRotationStrategy",
}

var retentionClasses = map[string]string{
	RetentionDelete: retentionPackage + "DeletionRetentionStrategy",
	RetentionClose:  retentionPackage + "ClosingRetentionStrategy",
	RetentionNone:   retentionPackage + "NoopRetentionStrategy",
}

// RotationStrategyNames lists the supported rotation strategy names, sorted.
func RotationStrategyNames() []string { return sortedKeys(rotationClasses) }

// RetentionStrategyNames lists the supported retention strategy names, sorted.
func RetentionStrategyNames() []string { return sortedKeys(retentionClasses) }

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// strategyName maps a class name back to its strategy name. A class this
// provider doesn't know (a plugin's strategy, say) is returned as is, so
// state shows it rather than a made-up name.
func strategyName(classes map[string]string, class string) string {
	for name, c := range classes {
		if c == class {
			return name
		}
	}
	return class
}

// IndexSetRotationStrategy is the nested rotation config. Only the fields
// of the strategy in use are set; Graylog omits the others on read, and
// omitempty keeps them out of requests.
//
//   - time-size-optimizing: index_lifetime_min/max (ISO 8601 periods)
//   - count: max_docs_per_index
//   - size: max_size (bytes)
//   - time: rotation_period, max_rotation_period (ISO 8601 periods),
//     rotate_empty_index_set
type IndexSetRotationStrategy struct {
	Type                string `json:"type"`
	IndexLifetimeMin    string `json:"index_lifetime_min,omitempty"`
	IndexLifetimeMax    string `json:"index_lifetime_max,omitempty"`
	MaxDocsPerIndex     int64  `json:"max_docs_per_index,omitempty"`
	MaxSize             int64  `json:"max_size,omitempty"`
	RotationPeriod      string `json:"rotation_period,omitempty"`
	MaxRotationPeriod   string `json:"max_rotation_period,omitempty"`
	RotateEmptyIndexSet bool   `json:"rotate_empty_index_set,omitempty"`
}

// IndexSetRetentionStrategy is the nested retention config; all three
// strategies take only max_number_of_indices.
type IndexSetRetentionStrategy struct {
	Type               string `json:"type"`
	MaxNumberOfIndices int64  `json:"max_number_of_indices"`
}

// DataTieringHotOnly is the only data tiering type in open source
// Graylog; "hot_warm" needs the Enterprise plugin.
const DataTieringHotOnly = "hot_only"

// IndexSetDataTiering is the data_tiering config: index lifetimes as ISO
// 8601 periods (HotOnlyDataTieringConfig, 7.x).
type IndexSetDataTiering struct {
	Type             string `json:"type"`
	IndexLifetimeMin string `json:"index_lifetime_min"`
	IndexLifetimeMax string `json:"index_lifetime_max"`
}

// IndexSetStrategies holds the rotation/retention strategies or data
// tiering of an index set, or of an index set template's config; both
// embed it, so its fields sit at the top level of their JSON.
type IndexSetStrategies struct {
	// Nil (and omitted) with data tiering set by SetDataTiering; Graylog
	// may still return them for an index set it made.
	RotationStrategyClass  string                     `json:"rotation_strategy_class,omitempty"`
	RotationStrategy       *IndexSetRotationStrategy  `json:"rotation_strategy,omitempty"`
	RetentionStrategyClass string                     `json:"retention_strategy_class,omitempty"`
	RetentionStrategy      *IndexSetRetentionStrategy `json:"retention_strategy,omitempty"`

	// UseLegacyRotation is false with DataTiering set, true without.
	// Always sent by the setters: an index set update that leaves it out
	// turns data tiering off, and a template defaults it to false.
	UseLegacyRotation *bool                `json:"use_legacy_rotation,omitempty"`
	DataTiering       *IndexSetDataTiering `json:"data_tiering,omitempty"`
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

	IndexSetStrategies

	// Read-only, set by Graylog
	CreationDate string `json:"creation_date,omitempty"`
	CanBeDefault bool   `json:"can_be_default,omitempty"`
	Default      bool   `json:"default,omitempty"`
}

// NewIndexSet builds an IndexSet with server-matching defaults for the
// fields Graylog requires but this provider doesn't expose (see IndexSet
// doc comment). Set the strategies with SetRotation and SetRetention.
func NewIndexSet(title, description, indexPrefix string, shards, replicas int64, indexAnalyzer string) *IndexSet {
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
	}
}

// SetRotation sets the rotation strategy by name (RotationCount, ...)
// with config's strategy fields; config.Type is filled in. Like
// SetRetention, it makes the index set a legacy one (no data tiering).
func (s *IndexSetStrategies) SetRotation(name string, config IndexSetRotationStrategy) error {
	class, ok := rotationClasses[name]
	if !ok {
		return fmt.Errorf("unknown rotation strategy %q", name)
	}
	config.Type = class + "Config"
	s.RotationStrategyClass = class
	s.RotationStrategy = &config
	s.useLegacyRotation()
	return nil
}

// SetRetention sets the retention strategy by name (RetentionDelete, ...).
func (s *IndexSetStrategies) SetRetention(name string, maxNumberOfIndices int64) error {
	class, ok := retentionClasses[name]
	if !ok {
		return fmt.Errorf("unknown retention strategy %q", name)
	}
	s.RetentionStrategyClass = class
	s.RetentionStrategy = &IndexSetRetentionStrategy{Type: class + "Config", MaxNumberOfIndices: maxNumberOfIndices}
	s.useLegacyRotation()
	return nil
}

func (s *IndexSetStrategies) useLegacyRotation() {
	legacy := true
	s.UseLegacyRotation = &legacy
	s.DataTiering = nil
}

// SetDataTiering makes the index set use data tiering of the given type
// (DataTieringHotOnly) and drops any rotation/retention strategy.
func (s *IndexSetStrategies) SetDataTiering(tieringType, indexLifetimeMin, indexLifetimeMax string) {
	legacy := false
	s.UseLegacyRotation = &legacy
	s.DataTiering = &IndexSetDataTiering{Type: tieringType, IndexLifetimeMin: indexLifetimeMin, IndexLifetimeMax: indexLifetimeMax}
	s.RotationStrategyClass, s.RotationStrategy = "", nil
	s.RetentionStrategyClass, s.RetentionStrategy = "", nil
}

// UsesDataTiering reports whether Graylog applies data tiering to the
// index set rather than its rotation/retention strategies. Graylog
// returns use_legacy_rotation = (data_tiering == null), so either says it.
func (s *IndexSetStrategies) UsesDataTiering() bool {
	return s.DataTiering != nil
}

// RotationName returns the rotation strategy name, or the class name if
// it isn't one this provider knows.
func (s *IndexSetStrategies) RotationName() string {
	return strategyName(rotationClasses, s.RotationStrategyClass)
}

// RetentionName returns the retention strategy name, or the class name if
// it isn't one this provider knows.
func (s *IndexSetStrategies) RetentionName() string {
	return strategyName(retentionClasses, s.RetentionStrategyClass)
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
	list, err := doJSON[indexSetsResponse](ctx, c, http.MethodGet, "/system/indices/index_sets", nil)
	if err != nil {
		return nil, err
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

	return uniqueMatch(indexSets, title, "index sets", "title", func(i *IndexSet) string { return i.Title })
}

// GetIndexSet retrieves an index set by ID
// Endpoint: GET /system/indices/index_sets/{id}
func (c *GraylogClient) GetIndexSet(ctx context.Context, id string) (*IndexSet, error) {
	return doJSON[IndexSet](ctx, c, http.MethodGet, "/system/indices/index_sets/"+url.PathEscape(id), nil, notFoundIsNil())
}

// CreateIndexSet creates a new index set
// Endpoint: POST /system/indices/index_sets
func (c *GraylogClient) CreateIndexSet(ctx context.Context, indexSet *IndexSet) (*IndexSet, error) {
	return doJSON[IndexSet](ctx, c, http.MethodPost, "/system/indices/index_sets", indexSet, accept(http.StatusCreated, http.StatusOK))
}

// UpdateIndexSet updates an existing index set
// Endpoint: PUT /system/indices/index_sets/{id}
func (c *GraylogClient) UpdateIndexSet(ctx context.Context, id string, indexSet *IndexSet) (*IndexSet, error) {
	return doJSON[IndexSet](ctx, c, http.MethodPut, "/system/indices/index_sets/"+url.PathEscape(id), indexSet)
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
	// A 404 means the index set is already gone — treat as success (see
	// DeleteInput for why). Holds even with deleteIndices=true: if the
	// index set itself is already gone, there is nothing left to delete
	// either way.
	path := fmt.Sprintf("/system/indices/index_sets/%s?delete_indices=%t", url.PathEscape(id), deleteIndices)
	return c.doNoContent(ctx, http.MethodDelete, path, nil, accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}
