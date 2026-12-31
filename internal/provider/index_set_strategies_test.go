package provider

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// wrappedError matches phrase in an error Terraform may have line-wrapped:
// any run of spaces in phrase matches any run of whitespace.
func wrappedError(phrase string) *regexp.Regexp {
	words := strings.Fields(phrase)
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(strings.Join(words, `\s+`))
}

// nullStrategies is an indexSetStrategyModel with every attribute null
// but max_number_of_indices (5), which a legacy config requires.
func nullStrategies() indexSetStrategyModel {
	return indexSetStrategyModel{
		RotationStrategy:    types.StringNull(),
		RotationMinLifetime: types.StringNull(),
		RotationMaxLifetime: types.StringNull(),
		RotationMaxDocs:     types.Int64Null(),
		RotationMaxSize:     types.Int64Null(),
		RotationPeriod:      types.StringNull(),
		RotationMaxPeriod:   types.StringNull(),
		RotateEmptyIndexSet: types.BoolNull(),
		RetentionStrategy:   types.StringNull(),
		MaxNumberOfIndices:  types.Int64Value(5),
		DataTiering:         types.ObjectNull(dataTieringAttrTypes),
	}
}

func hotOnly(min, max string) types.Object {
	return types.ObjectValueMust(dataTieringAttrTypes, map[string]attr.Value{
		"type":               types.StringValue("hot_only"),
		"index_lifetime_min": types.StringValue(min),
		"index_lifetime_max": types.StringValue(max),
	})
}

// tieringOnly is a data tiering config with nothing else set.
func tieringOnly(m *indexSetStrategyModel) {
	m.MaxNumberOfIndices = types.Int64Null()
	m.DataTiering = hotOnly("P30D", "P40D")
}

func TestValidateIndexSetStrategies(t *testing.T) {
	tests := []struct {
		name string
		edit func(m *indexSetStrategyModel)
		want []string // error details, in order; none = valid
	}{
		{"default strategy with lifetimes", func(m *indexSetStrategyModel) {
			m.RotationMinLifetime = types.StringValue("P30D")
			m.RotationMaxLifetime = types.StringValue("P40D")
		}, nil},
		{"default strategy without lifetimes", func(m *indexSetStrategyModel) {}, []string{
			`rotation_max_lifetime is required when rotation_strategy is "time-size-optimizing".`,
			`rotation_min_lifetime is required when rotation_strategy is "time-size-optimizing".`,
		}},
		{"unknown lifetimes count as set", func(m *indexSetStrategyModel) {
			m.RotationMinLifetime = types.StringUnknown()
			m.RotationMaxLifetime = types.StringUnknown()
		}, nil},
		{"legacy without max_number_of_indices", func(m *indexSetStrategyModel) {
			m.RotationMinLifetime = types.StringValue("P30D")
			m.RotationMaxLifetime = types.StringValue("P40D")
			m.MaxNumberOfIndices = types.Int64Null()
		}, []string{`max_number_of_indices is required unless data_tiering is set.`}},
		{"count", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringValue("count")
			m.RotationMaxDocs = types.Int64Value(1000)
		}, nil},
		{"size with another strategy's attribute", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringValue("size")
			m.RotationMaxSize = types.Int64Value(1024)
			m.RotationPeriod = types.StringValue("P1D")
		}, []string{`rotation_period only applies to rotation_strategy "time", not "size". Remove it.`}},
		{"time needs only rotation_period", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringValue("time")
			m.RotationPeriod = types.StringValue("P1D")
		}, nil},
		{"time with every option", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringValue("time")
			m.RotationPeriod = types.StringValue("P1D")
			m.RotationMaxPeriod = types.StringValue("P2D")
			m.RotateEmptyIndexSet = types.BoolValue(true)
		}, nil},
		{"rotate_empty_index_set = true outside time", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringValue("count")
			m.RotationMaxDocs = types.Int64Value(1000)
			m.RotateEmptyIndexSet = types.BoolValue(true)
		}, []string{`rotate_empty_index_set only applies to rotation_strategy "time", not "count". Remove it.`}},
		{"rotate_empty_index_set = false is accepted anywhere", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringValue("count")
			m.RotationMaxDocs = types.Int64Value(1000)
			m.RotateEmptyIndexSet = types.BoolValue(false)
		}, nil},
		{"unknown strategy skips the rotation check", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringUnknown()
			m.RotationMaxDocs = types.Int64Value(1000)
		}, nil},
		{"invalid strategy left to OneOf", func(m *indexSetStrategyModel) {
			m.RotationStrategy = types.StringValue("weekly")
		}, nil},
		{"data tiering alone", tieringOnly, nil},
		{"data tiering with rotate_empty_index_set = false", func(m *indexSetStrategyModel) {
			tieringOnly(m)
			m.RotateEmptyIndexSet = types.BoolValue(false)
		}, nil},
		{"data tiering with strategy attributes", func(m *indexSetStrategyModel) {
			tieringOnly(m)
			m.RotationMinLifetime = types.StringValue("P30D")
			m.RetentionStrategy = types.StringValue("delete")
			m.MaxNumberOfIndices = types.Int64Value(20)
		}, []string{
			`max_number_of_indices cannot be set together with data_tiering: Graylog ignores rotation and retention strategies on a data tiering index set. Remove it.`,
			`retention_strategy cannot be set together with data_tiering: Graylog ignores rotation and retention strategies on a data tiering index set. Remove it.`,
			`rotation_min_lifetime cannot be set together with data_tiering: Graylog ignores rotation and retention strategies on a data tiering index set. Remove it.`,
		}},
		{"unknown data tiering counts as set", func(m *indexSetStrategyModel) {
			m.DataTiering = types.ObjectUnknown(dataTieringAttrTypes)
			m.MaxNumberOfIndices = types.Int64Null()
			m.RotationStrategy = types.StringValue("count")
		}, []string{
			`rotation_strategy cannot be set together with data_tiering: Graylog ignores rotation and retention strategies on a data tiering index set. Remove it.`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := nullStrategies()
			tt.edit(&m)
			diags := validateIndexSetStrategies(m)
			var got []string
			for _, d := range diags.Errors() {
				got = append(got, d.Detail())
			}
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("errors:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestIndexSetErrorHint(t *testing.T) {
	disabled := errors.New(`API error 400: {"type":"ApiError","message":"retentionStrategyConfig"}`)
	if got := indexSetErrorHint(disabled, "close"); !strings.Contains(got, `retention_strategy "close" is most likely listed in disabled_retention_strategies`) {
		t.Errorf("hint = %q", got)
	}
	other := errors.New(`API error 400: {"type":"ApiError","message":"Index prefix 'x' would conflict with an existing index set!"}`)
	if got := indexSetErrorHint(other, "close"); got != "" {
		t.Errorf("hint for an unrelated error = %q, want none", got)
	}
}

func TestIndexSetStrategyFromAPI(t *testing.T) {
	is := &client.IndexSetStrategies{}
	if err := is.SetRotation(client.RotationTime, client.IndexSetRotationStrategy{RotationPeriod: "P1D", RotateEmptyIndexSet: true}); err != nil {
		t.Fatal(err)
	}
	if err := is.SetRetention(client.RetentionClose, 7); err != nil {
		t.Fatal(err)
	}
	got := indexSetStrategyFromAPI(is)
	want := nullStrategies()
	want.RotationStrategy = types.StringValue("time")
	want.RotationPeriod = types.StringValue("P1D")
	want.RotateEmptyIndexSet = types.BoolValue(true)
	want.RetentionStrategy = types.StringValue("close")
	want.MaxNumberOfIndices = types.Int64Value(7)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("legacy:\n got %+v\nwant %+v", got, want)
	}

	// A strategy class the provider doesn't know shows up as is.
	is.RotationStrategyClass = "com.example.PluginRotationStrategy"
	if got := indexSetStrategyFromAPI(is).RotationStrategy.ValueString(); got != is.RotationStrategyClass {
		t.Errorf("rotation_strategy = %q, want the raw class name", got)
	}

	// Data tiering, with the unused strategies Graylog's own templates
	// leave on the index set: only data_tiering is read.
	is.DataTiering = &client.IndexSetDataTiering{Type: "hot_only", IndexLifetimeMin: "P30D", IndexLifetimeMax: "P40D"}
	got = indexSetStrategyFromAPI(is)
	want = nullStrategies()
	tieringOnly(&want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("data tiering:\n got %+v\nwant %+v", got, want)
	}
}

// TestIndexSetFromPlan checks a plan becomes the request the client
// sends, through applyTo.
func TestIndexSetFromPlan(t *testing.T) {
	ctx := context.Background()
	plan := indexSetResourceModel{
		Title:                 types.StringValue("t"),
		Description:           types.StringValue(""),
		IndexPrefix:           types.StringValue("p"),
		Shards:                types.Int64Value(1),
		Replicas:              types.Int64Value(0),
		IndexAnalyzer:         types.StringValue("standard"),
		indexSetStrategyModel: nullStrategies(),
	}
	plan.RotationStrategy = types.StringValue("count")
	plan.RotationMaxDocs = types.Int64Value(1000)
	plan.RotateEmptyIndexSet = types.BoolValue(false)
	plan.RetentionStrategy = types.StringValue("none")

	is, err := indexSetFromPlan(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	wantRotation := client.IndexSetRotationStrategy{
		Type:            "org.graylog2.indexer.rotation.strategies.MessageCountRotationStrategyConfig",
		MaxDocsPerIndex: 1000,
	}
	if is.RotationStrategyClass != "org.graylog2.indexer.rotation.strategies.MessageCountRotationStrategy" || is.RotationStrategy == nil || *is.RotationStrategy != wantRotation {
		t.Errorf("rotation = %s %+v", is.RotationStrategyClass, is.RotationStrategy)
	}
	if is.RetentionStrategyClass != "org.graylog2.indexer.retention.strategies.NoopRetentionStrategy" || is.RetentionStrategy == nil ||
		is.RetentionStrategy.Type != "org.graylog2.indexer.retention.strategies.NoopRetentionStrategyConfig" ||
		is.RetentionStrategy.MaxNumberOfIndices != 5 {
		t.Errorf("retention = %s %+v", is.RetentionStrategyClass, is.RetentionStrategy)
	}
	if is.UseLegacyRotation == nil || !*is.UseLegacyRotation || is.DataTiering != nil {
		t.Errorf("legacy plan: use_legacy_rotation = %v, data_tiering = %+v", is.UseLegacyRotation, is.DataTiering)
	}

	tiered := plan
	tiered.indexSetStrategyModel = nullStrategies()
	tieringOnly(&tiered.indexSetStrategyModel)
	is, err = indexSetFromPlan(ctx, tiered)
	if err != nil {
		t.Fatal(err)
	}
	wantTiering := client.IndexSetDataTiering{Type: "hot_only", IndexLifetimeMin: "P30D", IndexLifetimeMax: "P40D"}
	if is.UseLegacyRotation == nil || *is.UseLegacyRotation || is.DataTiering == nil || *is.DataTiering != wantTiering ||
		is.RotationStrategy != nil || is.RetentionStrategy != nil || is.RotationStrategyClass != "" || is.RetentionStrategyClass != "" {
		t.Errorf("data tiering plan: %+v", is)
	}

	plan.RotationStrategy = types.StringValue("weekly")
	if _, err := indexSetFromPlan(ctx, plan); err == nil {
		t.Error("unknown rotation strategy: no error")
	}
}

// TestLegacyDefaultModifier runs the rotation_strategy and
// rotate_empty_index_set plan modifiers against a config with and
// without data_tiering.
func TestLegacyDefaultModifier(t *testing.T) {
	ctx := context.Background()
	var rs resource.SchemaResponse
	NewIndexSetResource().Schema(ctx, resource.SchemaRequest{}, &rs)

	// configFor builds a tfsdk.Config from the strategies, the other
	// attributes being null (irrelevant to the modifiers).
	configFor := func(m indexSetStrategyModel) tfsdk.Config {
		plan := tfsdk.Plan{Schema: rs.Schema}
		model := indexSetResourceModel{
			ID: types.StringNull(), Title: types.StringNull(), Description: types.StringNull(),
			IndexPrefix: types.StringNull(), Shards: types.Int64Null(), Replicas: types.Int64Null(),
			IndexAnalyzer: types.StringNull(), DeleteIndicesOnDestroy: types.BoolNull(), Default: types.BoolNull(),
			Writable: types.BoolNull(), CanBeDefault: types.BoolNull(), CreatedAt: types.StringNull(),
			indexSetStrategyModel: m, Timeouts: nullTimeouts(timeouts.Opts{Create: true}),
		}
		if diags := plan.Set(ctx, model); diags.HasError() {
			t.Fatal(diags)
		}
		return tfsdk.Config{Schema: rs.Schema, Raw: plan.Raw}
	}
	legacy := nullStrategies()
	tiered := nullStrategies()
	tieringOnly(&tiered)
	unknown := nullStrategies()
	unknown.DataTiering = types.ObjectUnknown(dataTieringAttrTypes)

	tests := []struct {
		name       string
		config     indexSetStrategyModel
		wantString types.String
		wantBool   types.Bool
	}{
		{"legacy gets the defaults", legacy, types.StringValue("time-size-optimizing"), types.BoolValue(false)},
		{"data tiering gets null", tiered, types.StringNull(), types.BoolNull()},
		{"unknown data tiering stays unknown", unknown, types.StringUnknown(), types.BoolUnknown()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := configFor(tt.config)
			plan := tfsdk.Plan{Schema: rs.Schema, Raw: config.Raw}

			sreq := planmodifier.StringRequest{Path: path.Root("rotation_strategy"), Config: config, Plan: plan,
				ConfigValue: types.StringNull(), PlanValue: types.StringUnknown()}
			sresp := &planmodifier.StringResponse{PlanValue: sreq.PlanValue}
			legacyDefaultString("time-size-optimizing").PlanModifyString(ctx, sreq, sresp)
			if sresp.Diagnostics.HasError() || !sresp.PlanValue.Equal(tt.wantString) {
				t.Errorf("string plan = %v (%v), want %v", sresp.PlanValue, sresp.Diagnostics, tt.wantString)
			}

			breq := planmodifier.BoolRequest{Path: path.Root("rotate_empty_index_set"), Config: config, Plan: plan,
				ConfigValue: types.BoolNull(), PlanValue: types.BoolUnknown()}
			bresp := &planmodifier.BoolResponse{PlanValue: breq.PlanValue}
			legacyDefaultBool(false).PlanModifyBool(ctx, breq, bresp)
			if bresp.Diagnostics.HasError() || !bresp.PlanValue.Equal(tt.wantBool) {
				t.Errorf("bool plan = %v (%v), want %v", bresp.PlanValue, bresp.Diagnostics, tt.wantBool)
			}
		})
	}

	// A value set in the config is left alone.
	sreq := planmodifier.StringRequest{Config: configFor(tiered), Plan: tfsdk.Plan{Schema: rs.Schema, Raw: configFor(tiered).Raw},
		ConfigValue: types.StringValue("count"), PlanValue: types.StringValue("count")}
	sresp := &planmodifier.StringResponse{PlanValue: sreq.PlanValue}
	legacyDefaultString("time-size-optimizing").PlanModifyString(ctx, sreq, sresp)
	if !sresp.PlanValue.Equal(types.StringValue("count")) {
		t.Errorf("configured value replaced by %v", sresp.PlanValue)
	}
}

// TestIndexSetSchemaEmbedsStrategies round-trips the resource and data
// source models, which embed indexSetStrategyModel, through their
// schemas: every strategy attribute must exist on both, under the same
// name as its tfsdk tag.
func TestIndexSetSchemaEmbedsStrategies(t *testing.T) {
	ctx := context.Background()

	var rs resource.SchemaResponse
	NewIndexSetResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	if rs.Diagnostics.HasError() {
		t.Fatal(rs.Diagnostics)
	}
	for _, strategies := range []indexSetStrategyModel{nullStrategies(), func() indexSetStrategyModel {
		m := nullStrategies()
		tieringOnly(&m)
		return m
	}()} {
		state := tfsdk.State{Schema: rs.Schema}
		in := indexSetResourceModel{
			ID: types.StringValue("is1"), Title: types.StringValue("t"), Description: types.StringValue(""),
			IndexPrefix: types.StringValue("p"), Shards: types.Int64Value(1), Replicas: types.Int64Value(0),
			IndexAnalyzer: types.StringValue("standard"), DeleteIndicesOnDestroy: types.BoolNull(),
			Default: types.BoolValue(false), Writable: types.BoolValue(true), CanBeDefault: types.BoolValue(true),
			CreatedAt: types.StringValue("2026-12-28T00:00:00Z"), indexSetStrategyModel: strategies,
			Timeouts: nullTimeouts(timeouts.Opts{Create: true}),
		}
		if diags := state.Set(ctx, in); diags.HasError() {
			t.Fatal(diags)
		}
		var out indexSetResourceModel
		if diags := state.Get(ctx, &out); diags.HasError() {
			t.Fatal(diags)
		}
		if !reflect.DeepEqual(out, in) {
			t.Errorf("resource round-trip:\n got %+v\nwant %+v", out, in)
		}

		var ds datasource.SchemaResponse
		NewIndexSetDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
		if ds.Diagnostics.HasError() {
			t.Fatal(ds.Diagnostics)
		}
		dsState := tfsdk.State{Schema: ds.Schema}
		dsIn := indexSetDataSourceModel{
			ID: types.StringValue("is1"), Title: types.StringValue("t"), Description: types.StringValue(""),
			IndexPrefix: types.StringValue("p"), Shards: types.Int64Value(1), Replicas: types.Int64Value(0),
			IndexAnalyzer: types.StringValue("standard"), Default: types.BoolValue(false), Writable: types.BoolValue(true),
			indexSetStrategyModel: strategies,
		}
		if diags := dsState.Set(ctx, dsIn); diags.HasError() {
			t.Fatal(diags)
		}
		var dsOut indexSetDataSourceModel
		if diags := dsState.Get(ctx, &dsOut); diags.HasError() {
			t.Fatal(diags)
		}
		if !reflect.DeepEqual(dsOut, dsIn) {
			t.Errorf("data source round-trip:\n got %+v\nwant %+v", dsOut, dsIn)
		}
	}
	for name := range indexSetStrategyDescriptions {
		if _, ok := rs.Schema.Attributes[name]; !ok {
			t.Errorf("resource schema has no %s", name)
		}
	}
}

// nullTimeouts is an unset timeouts block, as a configuration without one
// gives: the zero timeouts.Value has no attribute types.
func nullTimeouts(opts timeouts.Opts) timeouts.Value {
	attrTypes := map[string]attr.Type{}
	for name, set := range map[string]bool{"create": opts.Create, "read": opts.Read, "update": opts.Update, "delete": opts.Delete} {
		if set {
			attrTypes[name] = types.StringType
		}
	}
	return timeouts.Value{Object: types.ObjectNull(attrTypes)}
}
