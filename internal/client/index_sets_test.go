package client

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// TestCreateIndexSetStrategyBodies checks the strategy part of the body
// CreateIndexSet sends for each strategy: the class names Graylog expects,
// and only the chosen strategy's fields.
func TestCreateIndexSetStrategyBodies(t *testing.T) {
	const rot = "org.graylog2.indexer.rotation.strategies."
	const ret = "org.graylog2.indexer.retention.strategies."
	tests := []struct {
		name      string
		rotation  string
		config    IndexSetRotationStrategy
		retention string
		want      string
	}{
		{"time-size-optimizing + delete", RotationTimeSizeOptimizing, IndexSetRotationStrategy{IndexLifetimeMin: "P30D", IndexLifetimeMax: "P40D"}, RetentionDelete,
			`"rotation_strategy_class":"` + rot + `TimeBasedSizeOptimizingStrategy","rotation_strategy":{"type":"` + rot + `TimeBasedSizeOptimizingStrategyConfig","index_lifetime_min":"P30D","index_lifetime_max":"P40D"},` +
				`"retention_strategy_class":"` + ret + `DeletionRetentionStrategy","retention_strategy":{"type":"` + ret + `DeletionRetentionStrategyConfig","max_number_of_indices":3}`},
		{"count + close", RotationCount, IndexSetRotationStrategy{MaxDocsPerIndex: 1000}, RetentionClose,
			`"rotation_strategy_class":"` + rot + `MessageCountRotationStrategy","rotation_strategy":{"type":"` + rot + `MessageCountRotationStrategyConfig","max_docs_per_index":1000},` +
				`"retention_strategy_class":"` + ret + `ClosingRetentionStrategy","retention_strategy":{"type":"` + ret + `ClosingRetentionStrategyConfig","max_number_of_indices":3}`},
		{"size + none", RotationSize, IndexSetRotationStrategy{MaxSize: 1 << 30}, RetentionNone,
			`"rotation_strategy_class":"` + rot + `SizeBasedRotationStrategy","rotation_strategy":{"type":"` + rot + `SizeBasedRotationStrategyConfig","max_size":1073741824},` +
				`"retention_strategy_class":"` + ret + `NoopRetentionStrategy","retention_strategy":{"type":"` + ret + `NoopRetentionStrategyConfig","max_number_of_indices":3}`},
		{"time, every option", RotationTime, IndexSetRotationStrategy{RotationPeriod: "P1D", MaxRotationPeriod: "P2D", RotateEmptyIndexSet: true}, RetentionDelete,
			`"rotation_strategy_class":"` + rot + `TimeBasedRotationStrategy","rotation_strategy":{"type":"` + rot + `TimeBasedRotationStrategyConfig","rotation_period":"P1D","max_rotation_period":"P2D","rotate_empty_index_set":true},` +
				`"retention_strategy_class":"` + ret + `DeletionRetentionStrategy","retention_strategy":{"type":"` + ret + `DeletionRetentionStrategyConfig","max_number_of_indices":3}`},
		// No max_rotation_period: omitted, so Graylog keeps it null.
		{"time, period only", RotationTime, IndexSetRotationStrategy{RotationPeriod: "PT6H"}, RetentionDelete,
			`"rotation_strategy_class":"` + rot + `TimeBasedRotationStrategy","rotation_strategy":{"type":"` + rot + `TimeBasedRotationStrategyConfig","rotation_period":"PT6H"},` +
				`"retention_strategy_class":"` + ret + `DeletionRetentionStrategy","retention_strategy":{"type":"` + ret + `DeletionRetentionStrategyConfig","max_number_of_indices":3}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, c := newRouteServer(t, map[string]route{
				"POST /system/indices/index_sets": {http.StatusOK, `{"id":"is1"}`},
			})
			is := NewIndexSet("t", "", "p", 1, 0, "standard")
			if err := is.SetRotation(tt.rotation, tt.config); err != nil {
				t.Fatal(err)
			}
			if err := is.SetRetention(tt.retention, 3); err != nil {
				t.Fatal(err)
			}
			if _, err := c.CreateIndexSet(context.Background(), is); err != nil {
				t.Fatal(err)
			}
			expectRequests(t, s, `POST /system/indices/index_sets {"title":"t","index_prefix":"p","shards":1,"replicas":0,"index_analyzer":"standard",`+
				`"field_type_refresh_interval":5000,"index_optimization_max_num_segments":1,"index_optimization_disabled":false,"writable":true,`+tt.want+`,"use_legacy_rotation":true}`)
		})
	}
}

// TestUpdateIndexSetDataTieringBody checks a data tiering index set is
// sent with use_legacy_rotation = false, its data_tiering config and no
// strategies, even when it had some before (SetDataTiering drops them).
func TestUpdateIndexSetDataTieringBody(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"PUT /system/indices/index_sets/is1": {http.StatusOK, `{"id":"is1"}`},
	})
	is := NewIndexSet("t", "", "p", 1, 0, "standard")
	is.ID = "is1"
	if err := is.SetRotation(RotationCount, IndexSetRotationStrategy{MaxDocsPerIndex: 10}); err != nil {
		t.Fatal(err)
	}
	if err := is.SetRetention(RetentionDelete, 3); err != nil {
		t.Fatal(err)
	}
	is.SetDataTiering(DataTieringHotOnly, "P30D", "P40D")
	if _, err := c.UpdateIndexSet(context.Background(), "is1", is); err != nil {
		t.Fatal(err)
	}
	expectRequests(t, s, `PUT /system/indices/index_sets/is1 {"id":"is1","title":"t","index_prefix":"p","shards":1,"replicas":0,"index_analyzer":"standard",`+
		`"field_type_refresh_interval":5000,"index_optimization_max_num_segments":1,"index_optimization_disabled":false,"writable":true,`+
		`"use_legacy_rotation":false,"data_tiering":{"type":"hot_only","index_lifetime_min":"P30D","index_lifetime_max":"P40D"}}`)

	// And back: setting a strategy turns data tiering off again.
	if err := is.SetRotation(RotationCount, IndexSetRotationStrategy{MaxDocsPerIndex: 10}); err != nil {
		t.Fatal(err)
	}
	if is.UsesDataTiering() || is.UseLegacyRotation == nil || !*is.UseLegacyRotation {
		t.Errorf("after SetRotation: data_tiering %+v, use_legacy_rotation %v", is.DataTiering, is.UseLegacyRotation)
	}
}

func TestIndexSetStrategyNames(t *testing.T) {
	is := &IndexSet{}
	if err := is.SetRotation("weekly", IndexSetRotationStrategy{}); err == nil {
		t.Error("SetRotation(weekly): no error")
	}
	if err := is.SetRetention("archive", 1); err == nil {
		t.Error("SetRetention(archive): no error")
	}

	// Every name maps to a class and back.
	for _, name := range RotationStrategyNames() {
		if err := is.SetRotation(name, IndexSetRotationStrategy{}); err != nil || is.RotationName() != name {
			t.Errorf("rotation %q: err %v, name back %q", name, err, is.RotationName())
		}
	}
	for _, name := range RetentionStrategyNames() {
		if err := is.SetRetention(name, 1); err != nil || is.RetentionName() != name {
			t.Errorf("retention %q: err %v, name back %q", name, err, is.RetentionName())
		}
	}
	if got := RotationStrategyNames(); !slices.Equal(got, []string{"count", "size", "time", "time-size-optimizing"}) {
		t.Errorf("RotationStrategyNames() = %q", got)
	}
	if got := RetentionStrategyNames(); !slices.Equal(got, []string{"close", "delete", "none"}) {
		t.Errorf("RetentionStrategyNames() = %q", got)
	}

	// A class the provider doesn't know is returned as is.
	is.RotationStrategyClass = "com.example.PluginRotationStrategy"
	if got := is.RotationName(); got != is.RotationStrategyClass {
		t.Errorf("RotationName() = %q, want the raw class", got)
	}
}

// TestIndexSetDecodesEveryStrategy decodes GET responses shaped like
// Graylog's, for the strategies whose fields differ from the default.
func TestIndexSetDecodesEveryStrategy(t *testing.T) {
	const body = `{"id":"is1","rotation_strategy_class":"org.graylog2.indexer.rotation.strategies.TimeBasedRotationStrategy",
"rotation_strategy":{"type":"org.graylog2.indexer.rotation.strategies.TimeBasedRotationStrategyConfig","rotation_period":"P1D","max_rotation_period":null,"rotate_empty_index_set":false},
"retention_strategy_class":"org.graylog2.indexer.retention.strategies.NoopRetentionStrategy",
"retention_strategy":{"type":"org.graylog2.indexer.retention.strategies.NoopRetentionStrategyConfig","max_number_of_indices":2147483647}}`
	var is IndexSet
	if err := json.Unmarshal([]byte(body), &is); err != nil {
		t.Fatal(err)
	}
	if is.RotationName() != RotationTime || is.RotationStrategy.RotationPeriod != "P1D" || is.RotationStrategy.MaxRotationPeriod != "" {
		t.Errorf("rotation = %s %+v", is.RotationName(), is.RotationStrategy)
	}
	if is.RetentionName() != RetentionNone || is.RetentionStrategy.MaxNumberOfIndices != 2147483647 {
		t.Errorf("retention = %s %+v", is.RetentionName(), is.RetentionStrategy)
	}
}
