// index_set_strategies.go - rotation/retention strategy attributes shared
// by the graylog_index_set resource and data source.
package provider

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// indexSetStrategyModel holds the strategy attributes; embedded in both
// indexSetResourceModel and indexSetDataSourceModel.
type indexSetStrategyModel struct {
	RotationStrategy    types.String `tfsdk:"rotation_strategy"`
	RotationMinLifetime types.String `tfsdk:"rotation_min_lifetime"`
	RotationMaxLifetime types.String `tfsdk:"rotation_max_lifetime"`
	RotationMaxDocs     types.Int64  `tfsdk:"rotation_max_docs"`
	RotationMaxSize     types.Int64  `tfsdk:"rotation_max_size"`
	RotationPeriod      types.String `tfsdk:"rotation_period"`
	RotationMaxPeriod   types.String `tfsdk:"rotation_max_period"`
	RotateEmptyIndexSet types.Bool   `tfsdk:"rotate_empty_index_set"`
	RetentionStrategy   types.String `tfsdk:"retention_strategy"`
	MaxNumberOfIndices  types.Int64  `tfsdk:"max_number_of_indices"`
}

// rotationFields lists, per rotation strategy, the attributes that belong
// to it. Each is required with its strategy, except the ones in
// optionalRotationFields, and rejected with any other.
var rotationFields = map[string][]string{
	client.RotationTimeSizeOptimizing: {"rotation_min_lifetime", "rotation_max_lifetime"},
	client.RotationCount:              {"rotation_max_docs"},
	client.RotationSize:               {"rotation_max_size"},
	client.RotationTime:               {"rotation_period", "rotation_max_period", "rotate_empty_index_set"},
}

var optionalRotationFields = map[string]bool{
	"rotation_max_period":    true,
	"rotate_empty_index_set": true,
}

// indexSetStrategyDescriptions holds the per-attribute descriptions, shared by the
// resource and data source schemas.
var indexSetStrategyDescriptions = map[string]string{
	"rotation_strategy":      "When to start a new index: one of " + quotedList(client.RotationStrategyNames()) + ". Each strategy has its own attributes, whose descriptions start with the strategy name; setting another strategy's attribute is an error.",
	"rotation_min_lifetime":  "`time-size-optimizing` rotation: minimum index lifetime before rotation is considered, as an ISO 8601 duration (e.g. 'P30D').",
	"rotation_max_lifetime":  "`time-size-optimizing` rotation: maximum index lifetime before rotation is forced, as an ISO 8601 duration (e.g. 'P40D').",
	"rotation_max_docs":      "`count` rotation: maximum number of messages per index.",
	"rotation_max_size":      "`size` rotation: maximum index size on disk, in bytes.",
	"rotation_period":        "`time` rotation: how long an index is written to before rotation, as an ISO 8601 duration (e.g. 'P1D', 'PT6H').",
	"rotation_max_period":    "`time` rotation: optional upper bound on how long an index is written to, as an ISO 8601 duration.",
	"rotate_empty_index_set": "`time` rotation: whether to rotate an index that received no messages.",
	"retention_strategy":     "What to do with the oldest index once there are more than `max_number_of_indices`: one of " + quotedList(client.RetentionStrategyNames()) + ". The graylog.conf Graylog ships disables `none` and `close` (`disabled_retention_strategies`); Graylog then rejects them.",
	"max_number_of_indices":  "Number of indices to keep before the retention strategy acts on the oldest one. Graylog requires it with every retention strategy, `none` included, which ignores it.",
}

func quotedList(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = "`" + n + "`"
	}
	return strings.Join(quoted, ", ")
}

// indexSetStrategyResourceAttributes returns the resource schema
// attributes. The defaults keep configurations written before
// rotation_strategy/retention_strategy existed working unchanged.
func indexSetStrategyResourceAttributes() map[string]rschema.Attribute {
	d := indexSetStrategyDescriptions
	optionalString := func(name string) rschema.StringAttribute {
		return rschema.StringAttribute{Description: d[name], Optional: true}
	}
	return map[string]rschema.Attribute{
		"rotation_strategy": rschema.StringAttribute{
			Description: d["rotation_strategy"] + " Defaults to `time-size-optimizing`.",
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(client.RotationTimeSizeOptimizing),
			Validators:  []validator.String{stringvalidator.OneOf(client.RotationStrategyNames()...)},
		},
		"rotation_min_lifetime": optionalString("rotation_min_lifetime"),
		"rotation_max_lifetime": optionalString("rotation_max_lifetime"),
		"rotation_max_docs": rschema.Int64Attribute{
			Description: d["rotation_max_docs"],
			Optional:    true,
			// Graylog stores it as a Java int.
			Validators: []validator.Int64{int64validator.Between(1, math.MaxInt32)},
		},
		"rotation_max_size": rschema.Int64Attribute{
			Description: d["rotation_max_size"],
			Optional:    true,
			Validators:  []validator.Int64{int64validator.AtLeast(1)},
		},
		"rotation_period":     optionalString("rotation_period"),
		"rotation_max_period": optionalString("rotation_max_period"),
		// Optional + Computed + Default(false): Graylog always returns
		// this flag (false for strategies other than time), so a null
		// config value must plan as false to match what Read stores.
		"rotate_empty_index_set": rschema.BoolAttribute{
			Description: d["rotate_empty_index_set"] + " Defaults to false.",
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(false),
		},
		"retention_strategy": rschema.StringAttribute{
			Description: d["retention_strategy"] + " Defaults to `delete`.",
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(client.RetentionDelete),
			Validators:  []validator.String{stringvalidator.OneOf(client.RetentionStrategyNames()...)},
		},
		"max_number_of_indices": rschema.Int64Attribute{
			Description: d["max_number_of_indices"],
			Required:    true,
			Validators:  []validator.Int64{int64validator.Between(1, math.MaxInt32)},
		},
	}
}

// indexSetStrategyDataSourceAttributes returns the same attributes,
// all computed, for the data source.
func indexSetStrategyDataSourceAttributes() map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{}
	for name, desc := range indexSetStrategyDescriptions {
		switch name {
		case "rotation_max_docs", "rotation_max_size", "max_number_of_indices":
			attrs[name] = schema.Int64Attribute{Description: desc, Computed: true}
		case "rotate_empty_index_set":
			attrs[name] = schema.BoolAttribute{Description: desc, Computed: true}
		default:
			attrs[name] = schema.StringAttribute{Description: desc, Computed: true}
		}
	}
	return attrs
}

// validateIndexSetStrategies checks that the rotation attributes set in
// config match rotation_strategy: the strategy's required attributes are
// there, and no other strategy's are. An unknown rotation_strategy skips
// the check; an unknown attribute counts as set.
func validateIndexSetStrategies(m indexSetStrategyModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if m.RotationStrategy.IsUnknown() {
		return diags
	}
	strategy := client.RotationTimeSizeOptimizing
	if !m.RotationStrategy.IsNull() {
		strategy = m.RotationStrategy.ValueString()
	}
	own, known := rotationFields[strategy]
	if !known {
		return diags // stringvalidator.OneOf reports it
	}
	values := m.rotationValues()
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names) // stable diagnostics order
	for _, name := range names {
		value := values[name]
		belongs := slices.Contains(own, name)
		// rotate_empty_index_set = false is the value every strategy
		// reads back with, so stating it is harmless anywhere.
		set := !value.IsNull() && !value.Equal(types.BoolValue(false))
		switch {
		case belongs && !set && !optionalRotationFields[name]:
			diags.AddAttributeError(path.Root(name), "Missing rotation attribute",
				fmt.Sprintf("%s is required when rotation_strategy is %q.", name, strategy))
		case !belongs && set:
			diags.AddAttributeError(path.Root(name), "Rotation attribute not used by this strategy",
				fmt.Sprintf("%s only applies to rotation_strategy %q, not %q. Remove it.", name, ownerOf(name), strategy))
		}
	}
	return diags
}

func (m indexSetStrategyModel) rotationValues() map[string]attr.Value {
	return map[string]attr.Value{
		"rotation_min_lifetime":  m.RotationMinLifetime,
		"rotation_max_lifetime":  m.RotationMaxLifetime,
		"rotation_max_docs":      m.RotationMaxDocs,
		"rotation_max_size":      m.RotationMaxSize,
		"rotation_period":        m.RotationPeriod,
		"rotation_max_period":    m.RotationMaxPeriod,
		"rotate_empty_index_set": m.RotateEmptyIndexSet,
	}
}

func ownerOf(field string) string {
	for strategy, fields := range rotationFields {
		if slices.Contains(fields, field) {
			return strategy
		}
	}
	return ""
}

// applyTo sets is's rotation and retention strategies from a plan that
// passed validateIndexSetStrategies, so only the chosen strategy's
// attributes are non-null; null ones become zero values, which
// IndexSetRotationStrategy's omitempty keeps out of the request.
func (m indexSetStrategyModel) applyTo(is *client.IndexSet) error {
	if err := is.SetRotation(m.RotationStrategy.ValueString(), client.IndexSetRotationStrategy{
		IndexLifetimeMin:    m.RotationMinLifetime.ValueString(),
		IndexLifetimeMax:    m.RotationMaxLifetime.ValueString(),
		MaxDocsPerIndex:     m.RotationMaxDocs.ValueInt64(),
		MaxSize:             m.RotationMaxSize.ValueInt64(),
		RotationPeriod:      m.RotationPeriod.ValueString(),
		MaxRotationPeriod:   m.RotationMaxPeriod.ValueString(),
		RotateEmptyIndexSet: m.RotateEmptyIndexSet.ValueBool(),
	}); err != nil {
		return err
	}
	return is.SetRetention(m.RetentionStrategy.ValueString(), m.MaxNumberOfIndices.ValueInt64())
}

// indexSetStrategyFromAPI maps the API's strategies to the attributes.
// Graylog only returns the fields of the strategy in use, so an empty
// field maps to null, matching an unset attribute.
func indexSetStrategyFromAPI(is *client.IndexSet) indexSetStrategyModel {
	r := is.RotationStrategy
	return indexSetStrategyModel{
		RotationStrategy:    types.StringValue(is.RotationName()),
		RotationMinLifetime: stringOrNull(r.IndexLifetimeMin),
		RotationMaxLifetime: stringOrNull(r.IndexLifetimeMax),
		RotationMaxDocs:     int64OrNull(r.MaxDocsPerIndex),
		RotationMaxSize:     int64OrNull(r.MaxSize),
		RotationPeriod:      stringOrNull(r.RotationPeriod),
		RotationMaxPeriod:   stringOrNull(r.MaxRotationPeriod),
		RotateEmptyIndexSet: types.BoolValue(r.RotateEmptyIndexSet),
		RetentionStrategy:   types.StringValue(is.RetentionName()),
		MaxNumberOfIndices:  types.Int64Value(is.RetentionStrategy.MaxNumberOfIndices),
	}
}

// indexSetErrorHint explains a create/update error Graylog leaves cryptic.
// A retention strategy disabled in graylog.conf (disabled_retention_strategies,
// which Graylog's shipped config sets to "none,close") gets a 400 whose
// message is just the validation field name, "retentionStrategyConfig"
// (RetentionStrategyConfig.FIELD_NAME, 7.x). Returns "" for other errors.
func indexSetErrorHint(err error, retentionStrategy string) string {
	if !strings.Contains(err.Error(), `"message":"retentionStrategyConfig"`) {
		return ""
	}
	return fmt.Sprintf("\n\nGraylog rejected the retention strategy without saying why: retention_strategy %q is most likely listed in disabled_retention_strategies in graylog.conf. The graylog.conf Graylog ships disables \"none\" and \"close\".", retentionStrategy)
}

func stringOrNull(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}

func int64OrNull(v int64) types.Int64 {
	if v == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(v)
}
