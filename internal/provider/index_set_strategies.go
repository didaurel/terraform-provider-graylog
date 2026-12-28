// index_set_strategies.go - rotation/retention strategy and data tiering
// attributes shared by the graylog_index_set resource and data source.
//
// An index set either uses rotation/retention strategies (Graylog's
// "legacy" rotation) or data tiering, never both: with data_tiering set,
// every strategy attribute must be unset and reads back null.
package provider

import (
	"context"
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// indexSetStrategyModel holds the strategy and data tiering attributes;
// embedded in both indexSetResourceModel and indexSetDataSourceModel.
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
	DataTiering         types.Object `tfsdk:"data_tiering"`
}

// dataTieringModel is the data_tiering object.
type dataTieringModel struct {
	Type             types.String `tfsdk:"type"`
	IndexLifetimeMin types.String `tfsdk:"index_lifetime_min"`
	IndexLifetimeMax types.String `tfsdk:"index_lifetime_max"`
}

var dataTieringAttrTypes = map[string]attr.Type{
	"type":               types.StringType,
	"index_lifetime_min": types.StringType,
	"index_lifetime_max": types.StringType,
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

const legacyOnly = " Not used with `data_tiering`."

// indexSetStrategyDescriptions holds the per-attribute descriptions of
// the strategy attributes, shared by the resource and data source schemas.
var indexSetStrategyDescriptions = map[string]string{
	"rotation_strategy":      "When to start a new index: one of " + quotedList(client.RotationStrategyNames()) + ". Each strategy has its own attributes, whose descriptions start with the strategy name; setting another strategy's attribute is an error." + legacyOnly,
	"rotation_min_lifetime":  "`time-size-optimizing` rotation: minimum index lifetime before rotation is considered, as an ISO 8601 duration (e.g. 'P30D').",
	"rotation_max_lifetime":  "`time-size-optimizing` rotation: maximum index lifetime before rotation is forced, as an ISO 8601 duration (e.g. 'P40D').",
	"rotation_max_docs":      "`count` rotation: maximum number of messages per index.",
	"rotation_max_size":      "`size` rotation: maximum index size on disk, in bytes.",
	"rotation_period":        "`time` rotation: how long an index is written to before rotation, as an ISO 8601 duration (e.g. 'P1D', 'PT6H').",
	"rotation_max_period":    "`time` rotation: optional upper bound on how long an index is written to, as an ISO 8601 duration.",
	"rotate_empty_index_set": "`time` rotation: whether to rotate an index that received no messages.",
	"retention_strategy":     "What to do with the oldest index once there are more than `max_number_of_indices`: one of " + quotedList(client.RetentionStrategyNames()) + ". The graylog.conf Graylog ships disables `none` and `close` (`disabled_retention_strategies`); Graylog then rejects them." + legacyOnly,
	"max_number_of_indices":  "Number of indices to keep before the retention strategy acts on the oldest one. Graylog requires it with every retention strategy, `none` included, which ignores it. Required unless `data_tiering` is set.",
}

const dataTieringDescription = "Data tiering instead of rotation and retention strategies: Graylog rotates indices and deletes the oldest from their lifetimes. When set, leave every `rotation_*`, `retention_strategy` and `max_number_of_indices` attribute unset."

var dataTieringFieldDescriptions = map[string]string{
	"type":               "Data tiering type. Only `hot_only` is supported (`hot_warm` needs Graylog Enterprise).",
	"index_lifetime_min": "Minimum index lifetime, as an ISO 8601 duration (e.g. 'P30D'): indices are kept at least this long.",
	"index_lifetime_max": "Maximum index lifetime, as an ISO 8601 duration (e.g. 'P40D'): indices are deleted after this long.",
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
// rotation_strategy/retention_strategy existed working unchanged; they
// apply only without data_tiering (legacyDefault).
func indexSetStrategyResourceAttributes() map[string]rschema.Attribute {
	d := indexSetStrategyDescriptions
	optionalString := func(name string) rschema.StringAttribute {
		return rschema.StringAttribute{Description: d[name], Optional: true}
	}
	return map[string]rschema.Attribute{
		"rotation_strategy": rschema.StringAttribute{
			Description:   d["rotation_strategy"] + " Defaults to `time-size-optimizing`.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.String{legacyDefaultString(client.RotationTimeSizeOptimizing)},
			Validators:    []validator.String{stringvalidator.OneOf(client.RotationStrategyNames()...)},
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
		// Optional + Computed, false by default: Graylog always returns
		// this flag for a legacy index set (false for strategies other
		// than time), so a null config value must plan as false to match
		// what Read stores.
		"rotate_empty_index_set": rschema.BoolAttribute{
			Description:   d["rotate_empty_index_set"] + " Defaults to false.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.Bool{legacyDefaultBool(false)},
		},
		"retention_strategy": rschema.StringAttribute{
			Description:   d["retention_strategy"] + " Defaults to `delete`.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.String{legacyDefaultString(client.RetentionDelete)},
			Validators:    []validator.String{stringvalidator.OneOf(client.RetentionStrategyNames()...)},
		},
		"max_number_of_indices": rschema.Int64Attribute{
			Description: d["max_number_of_indices"],
			Optional:    true,
			Validators:  []validator.Int64{int64validator.Between(1, math.MaxInt32)},
		},
		"data_tiering": rschema.SingleNestedAttribute{
			Description: dataTieringDescription,
			Optional:    true,
			Attributes: map[string]rschema.Attribute{
				"type": rschema.StringAttribute{
					Description: dataTieringFieldDescriptions["type"] + " Defaults to `hot_only`.",
					Optional:    true,
					Computed:    true,
					Default:     stringdefault.StaticString(client.DataTieringHotOnly),
					Validators:  []validator.String{stringvalidator.OneOf(client.DataTieringHotOnly)},
				},
				"index_lifetime_min": rschema.StringAttribute{
					Description: dataTieringFieldDescriptions["index_lifetime_min"],
					Required:    true,
				},
				"index_lifetime_max": rschema.StringAttribute{
					Description: dataTieringFieldDescriptions["index_lifetime_max"],
					Required:    true,
				},
			},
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
	tiering := map[string]schema.Attribute{}
	for name, desc := range dataTieringFieldDescriptions {
		tiering[name] = schema.StringAttribute{Description: desc, Computed: true}
	}
	attrs["data_tiering"] = schema.SingleNestedAttribute{
		Description: "Data tiering settings, if the index set uses data tiering instead of rotation and retention strategies (which are then null).",
		Computed:    true,
		Attributes:  tiering,
	}
	return attrs
}

// legacyDefaultString / legacyDefaultBool plan a null config value as
// value without data_tiering, and as null with it (Read stores null
// strategy attributes for a data tiering index set). A plain schema
// Default can't depend on another attribute.
func legacyDefaultString(value string) planmodifier.String {
	return legacyDefaultModifier{value: types.StringValue(value)}
}

func legacyDefaultBool(value bool) planmodifier.Bool {
	return legacyDefaultModifier{value: types.BoolValue(value)}
}

type legacyDefaultModifier struct {
	value attr.Value
}

func (m legacyDefaultModifier) Description(context.Context) string {
	return fmt.Sprintf("Defaults to %s without data_tiering, null with it.", m.value)
}

func (m legacyDefaultModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m legacyDefaultModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	switch tiering, diags := dataTieringConfig(ctx, req.Config); {
	case diags.HasError():
		resp.Diagnostics.Append(diags...)
	case tiering.IsUnknown():
		resp.PlanValue = types.StringUnknown()
	case tiering.IsNull():
		resp.PlanValue = m.value.(types.String)
	default:
		resp.PlanValue = types.StringNull()
	}
}

func (m legacyDefaultModifier) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	switch tiering, diags := dataTieringConfig(ctx, req.Config); {
	case diags.HasError():
		resp.Diagnostics.Append(diags...)
	case tiering.IsUnknown():
		resp.PlanValue = types.BoolUnknown()
	case tiering.IsNull():
		resp.PlanValue = m.value.(types.Bool)
	default:
		resp.PlanValue = types.BoolNull()
	}
}

func dataTieringConfig(ctx context.Context, config tfsdk.Config) (types.Object, diag.Diagnostics) {
	var tiering types.Object
	diags := config.GetAttribute(ctx, path.Root("data_tiering"), &tiering)
	return tiering, diags
}

// validateIndexSetStrategies checks the config is either a data tiering
// one, with no strategy attribute set, or a legacy one whose rotation
// attributes match rotation_strategy (the strategy's required attributes
// are there, no other strategy's are) and that has max_number_of_indices.
// An unknown rotation_strategy skips the rotation check; an unknown
// attribute, data_tiering included, counts as set.
func validateIndexSetStrategies(m indexSetStrategyModel) diag.Diagnostics {
	var diags diag.Diagnostics
	values := m.rotationValues()
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names) // stable diagnostics order
	// rotate_empty_index_set = false is the value every strategy reads
	// back with, so stating it is harmless anywhere.
	isSet := func(v attr.Value) bool { return !v.IsNull() && !v.Equal(types.BoolValue(false)) }

	if !m.DataTiering.IsNull() {
		values["rotation_strategy"] = m.RotationStrategy
		values["retention_strategy"] = m.RetentionStrategy
		values["max_number_of_indices"] = m.MaxNumberOfIndices
		names = append(names, "max_number_of_indices", "retention_strategy", "rotation_strategy")
		sort.Strings(names)
		for _, name := range names {
			if isSet(values[name]) {
				diags.AddAttributeError(path.Root(name), "Attribute not used with data tiering",
					fmt.Sprintf("%s cannot be set together with data_tiering: Graylog ignores rotation and retention strategies on a data tiering index set. Remove it.", name))
			}
		}
		return diags
	}

	if m.MaxNumberOfIndices.IsNull() {
		diags.AddAttributeError(path.Root("max_number_of_indices"), "Missing retention attribute",
			"max_number_of_indices is required unless data_tiering is set.")
	}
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
	for _, name := range names {
		belongs := slices.Contains(own, name)
		set := isSet(values[name])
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

// applyTo sets is's data tiering, or its rotation and retention
// strategies, from a plan that passed validateIndexSetStrategies, so
// only the chosen strategy's attributes are non-null; null ones become
// zero values, which IndexSetRotationStrategy's omitempty keeps out of
// the request.
func (m indexSetStrategyModel) applyTo(ctx context.Context, is *client.IndexSetStrategies) error {
	if !m.DataTiering.IsNull() {
		var tiering dataTieringModel
		if diags := m.DataTiering.As(ctx, &tiering, basetypes.ObjectAsOptions{}); diags.HasError() {
			return fmt.Errorf("reading data_tiering: %v", diags)
		}
		is.SetDataTiering(tiering.Type.ValueString(), tiering.IndexLifetimeMin.ValueString(), tiering.IndexLifetimeMax.ValueString())
		return nil
	}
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

// indexSetStrategyFromAPI maps the API's data tiering or strategies to
// the attributes. For a data tiering index set the strategies are left
// null even if Graylog returns some (its own templates store unused
// ones), since Graylog ignores them. Graylog only returns the fields of
// the strategy in use, so an empty field maps to null, matching an unset
// attribute.
func indexSetStrategyFromAPI(is *client.IndexSetStrategies) indexSetStrategyModel {
	m := indexSetStrategyModel{
		RotationStrategy:    types.StringNull(),
		RotationMinLifetime: types.StringNull(),
		RotationMaxLifetime: types.StringNull(),
		RotationMaxDocs:     types.Int64Null(),
		RotationMaxSize:     types.Int64Null(),
		RotationPeriod:      types.StringNull(),
		RotationMaxPeriod:   types.StringNull(),
		RotateEmptyIndexSet: types.BoolNull(),
		RetentionStrategy:   types.StringNull(),
		MaxNumberOfIndices:  types.Int64Null(),
		DataTiering:         types.ObjectNull(dataTieringAttrTypes),
	}
	if is.UsesDataTiering() {
		m.DataTiering = types.ObjectValueMust(dataTieringAttrTypes, map[string]attr.Value{
			"type":               types.StringValue(is.DataTiering.Type),
			"index_lifetime_min": types.StringValue(is.DataTiering.IndexLifetimeMin),
			"index_lifetime_max": types.StringValue(is.DataTiering.IndexLifetimeMax),
		})
		return m
	}
	if r := is.RotationStrategy; r != nil {
		m.RotationStrategy = types.StringValue(is.RotationName())
		m.RotationMinLifetime = stringOrNull(r.IndexLifetimeMin)
		m.RotationMaxLifetime = stringOrNull(r.IndexLifetimeMax)
		m.RotationMaxDocs = int64OrNull(r.MaxDocsPerIndex)
		m.RotationMaxSize = int64OrNull(r.MaxSize)
		m.RotationPeriod = stringOrNull(r.RotationPeriod)
		m.RotationMaxPeriod = stringOrNull(r.MaxRotationPeriod)
		m.RotateEmptyIndexSet = types.BoolValue(r.RotateEmptyIndexSet)
	}
	if r := is.RetentionStrategy; r != nil {
		m.RetentionStrategy = types.StringValue(is.RetentionName())
		m.MaxNumberOfIndices = types.Int64Value(r.MaxNumberOfIndices)
	}
	return m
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
