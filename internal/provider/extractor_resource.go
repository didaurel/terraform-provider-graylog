// extractor_resource.go - Terraform resource for Graylog input extractors
//
// Like graylog_stream_rule, an extractor only exists in the context of
// its parent (here, an input), with its own dedicated endpoints and ID —
// composite import ID ("input_id/extractor_id"), same reasoning.
//
// configuration and converters are JSON strings, not native schemas,
// for the same reason as graylog_input's configuration: their shape is
// entirely specific to the extractor type.
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                 = &extractorResource{}
	_ resource.ResourceWithConfigure    = &extractorResource{}
	_ resource.ResourceWithImportState  = &extractorResource{}
	_ resource.ResourceWithUpgradeState = &extractorResource{}
	_ resource.ResourceWithIdentity     = &extractorResource{}
)

// extractorResource implements the graylog_extractor resource
type extractorResource struct {
	client *client.GraylogClient
}

// extractorResourceModel maps the Terraform schema to Go types.
type extractorResourceModel struct {
	ID             types.String         `tfsdk:"id"`
	InputID        types.String         `tfsdk:"input_id"`
	Title          types.String         `tfsdk:"title"`
	Type           types.String         `tfsdk:"type"`
	CursorStrategy types.String         `tfsdk:"cursor_strategy"`
	SourceField    types.String         `tfsdk:"source_field"`
	TargetField    types.String         `tfsdk:"target_field"`
	Configuration  jsontypes.Normalized `tfsdk:"configuration"`
	Converters     jsontypes.Normalized `tfsdk:"converters"`
	ConditionType  types.String         `tfsdk:"condition_type"`
	ConditionValue types.String         `tfsdk:"condition_value"`
}

// NewExtractorResource is the constructor called by the provider
func NewExtractorResource() resource.Resource {
	return &extractorResource{}
}

// Metadata sets the resource type name: "graylog_extractor"
func (r *extractorResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extractor"
}

// Schema defines the attributes available in the .tf file.
func (r *extractorResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 (0.2.0): attribute renames, see UpgradeState.
		Version:     1,
		Description: "Manages a field extractor on a Graylog input",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned extractor ID (used for import, alongside input_id)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"input_id": schema.StringAttribute{
				Description: "ID of the input this extractor runs on (see graylog_input)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// An extractor only exists within its input's own
					// /system/inputs/{id}/extractors/{id} endpoint —
					// there's no API to move one to a different input.
					stringplanmodifier.RequiresReplace(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the extractor",
				Required:    true,
			},
			"type": schema.StringAttribute{
				Description: "Extractor type (e.g. 'regex', 'grok', 'json', 'substring', 'copy_input')",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// Changing the extractor algorithm fundamentally
					// changes configuration's required shape.
					stringplanmodifier.RequiresReplace(),
				},
			},
			"cursor_strategy": schema.StringAttribute{
				Description: "'copy' (extract into target_field) or 'cut' (move into target_field, removing it from source_field)",
				Required:    true,
			},
			"source_field": schema.StringAttribute{
				Description: "Message field this extractor reads from",
				Required:    true,
			},
			// Computed for the same reason as converters/condition_value
			// above: Graylog always returns a value (an empty string if
			// not applicable to the extractor type).
			"target_field": schema.StringAttribute{
				Description: "Message field to write the extracted value to (not used by every extractor type, e.g. 'copy_input'). Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			// CustomType: jsontypes.NormalizedType compares JSON by content
			// (ignoring key order/whitespace), not raw text — see
			// graylog_input's "configuration" for why this matters.
			"configuration": schema.StringAttribute{
				Description: "Extractor-type-specific configuration, as a JSON object (use jsonencode(...)). Keys vary entirely by extractor type.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
			},
			// Computed because Graylog always returns a value here (an
			// empty "[]" if none were configured) — without Computed,
			// leaving this unset in config caused a real "provider
			// produced inconsistent result" apply failure (found via
			// acceptance testing): plan says null, but the provider always
			// writes back the server's actual (non-null) array.
			"converters": schema.StringAttribute{
				Description: "Converters to apply to the extracted value, as a JSON array (use jsonencode([...])). Defaults to an empty list if omitted.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("[]"),
			},
			"condition_type": schema.StringAttribute{
				Description: "'none', 'string', or 'regex' — whether this extractor only runs when a condition matches",
				Required:    true,
			},
			// Computed for the same reason as converters: Graylog always
			// returns a value (an empty string if unset).
			"condition_value": schema.StringAttribute{
				Description: "Condition to check when condition_type is 'string' or 'regex'. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *extractorResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create decodes configuration/converters and calls the API to create the
// extractor
func (r *extractorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan extractorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	writeReq, diags := r.buildWriteRequest(&plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateExtractor(ctx, plan.InputID.ValueString(), writeReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating extractor",
			fmt.Sprintf("Could not create extractor %s on input %s: %s", plan.Title.ValueString(), plan.InputID.ValueString(), err),
		)
		return
	}

	diags = r.mapExtractorToState(created, plan.InputID.ValueString(), &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(extractorIdentity.set(ctx, resp.Identity, plan.InputID.ValueString(), plan.ID.ValueString())...)
}

// Read fetches the current extractor from Graylog and updates the Terraform state
func (r *extractorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state extractorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	extractor, err := r.client.GetExtractor(ctx, state.InputID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading extractor",
			fmt.Sprintf("Could not read extractor %s on input %s: %s", state.ID.ValueString(), state.InputID.ValueString(), err),
		)
		return
	}

	if extractor == nil {
		extractorIdentity.remove(ctx, resp, state.InputID.ValueString(), state.ID.ValueString())
		return
	}

	diags := r.mapExtractorToState(extractor, state.InputID.ValueString(), &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(extractorIdentity.set(ctx, resp.Identity, state.InputID.ValueString(), state.ID.ValueString())...)
}

// Update sends the new attribute values to the API
func (r *extractorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan extractorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state extractorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	writeReq, diags := r.buildWriteRequest(&plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateExtractor(ctx, state.InputID.ValueString(), state.ID.ValueString(), writeReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating extractor",
			fmt.Sprintf("Could not update extractor %s on input %s: %s", state.ID.ValueString(), state.InputID.ValueString(), err),
		)
		return
	}

	diags = r.mapExtractorToState(updated, state.InputID.ValueString(), &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(extractorIdentity.set(ctx, resp.Identity, plan.InputID.ValueString(), plan.ID.ValueString())...)
}

// Delete removes the extractor from its input
func (r *extractorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state extractorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteExtractor(ctx, state.InputID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting extractor",
			fmt.Sprintf("Could not delete extractor %s on input %s: %s", state.ID.ValueString(), state.InputID.ValueString(), err),
		)
	}
}

var extractorIdentity = compositeIdentity{
	parentAttr: "input_id", parentDesc: "ID of the input the extractor belongs to.",
	childAttr: "extractor_id", childDesc: "ID of the extractor.",
}

func (r *extractorResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = extractorIdentity.schema()
}

// ImportState accepts `<input_id>/<extractor_id>` or, with
// Terraform/OpenTofu 1.12+, an identity with input_id and extractor_id.
func (r *extractorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	inputID, extractorID, diags := extractorIdentity.importIDs(ctx, req)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("input_id"), inputID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), extractorID)...)
	resp.Diagnostics.Append(extractorIdentity.set(ctx, resp.Identity, inputID, extractorID)...)
}

// buildWriteRequest decodes configuration/converters JSON and builds
// the API request body.
func (r *extractorResource) buildWriteRequest(plan *extractorResourceModel) (*client.ExtractorWriteRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	config, err := decodeJSONObject("configuration", plan.Configuration.ValueString())
	if err != nil {
		diags.AddError("Invalid configuration", err.Error())
		return nil, diags
	}

	converters := []map[string]interface{}{}
	if !plan.Converters.IsNull() && plan.Converters.ValueString() != "" {
		if err := json.Unmarshal([]byte(plan.Converters.ValueString()), &converters); err != nil {
			diags.AddError("Invalid converters", fmt.Sprintf("converters must be a valid JSON array: %s", err))
			return nil, diags
		}
		// JSON null decodes to a nil slice without error. Sending it, or []
		// instead, would read back as [] and differ from the configured
		// "null": rejected with a clear message instead.
		if converters == nil {
			diags.AddError("Invalid converters", "converters must be a JSON array, not null: omit it or use [] for no converters")
			return nil, diags
		}
	}

	return &client.ExtractorWriteRequest{
		Title:           plan.Title.ValueString(),
		ExtractorType:   plan.Type.ValueString(),
		CursorStrategy:  plan.CursorStrategy.ValueString(),
		SourceField:     plan.SourceField.ValueString(),
		TargetField:     plan.TargetField.ValueString(),
		ExtractorConfig: config,
		Converters:      converters,
		ConditionType:   plan.ConditionType.ValueString(),
		ConditionValue:  plan.ConditionValue.ValueString(),
	}, diags
}

// mapExtractorToState maps API response fields to the Terraform state model.
func (r *extractorResource) mapExtractorToState(extractor *client.Extractor, inputID string, model *extractorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(extractor.ID)
	model.InputID = types.StringValue(inputID)
	model.Title = types.StringValue(extractor.Title)
	model.Type = types.StringValue(extractor.Type)
	model.CursorStrategy = types.StringValue(extractor.CursorStrategy)
	model.SourceField = types.StringValue(extractor.SourceField)
	model.TargetField = types.StringValue(extractor.TargetField)
	model.ConditionType = types.StringValue(extractor.ConditionType)
	model.ConditionValue = types.StringValue(extractor.ConditionValue)

	configJSON, err := json.Marshal(extractor.ExtractorConfig)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	convertersJSON, err := json.Marshal(extractor.Converters)
	if err != nil {
		diags.AddError("Error encoding converters", err.Error())
		return diags
	}
	model.Converters = jsontypes.NewNormalizedValue(string(convertersJSON))

	return diags
}

// UpgradeState migrates a 0.1.x (version 0) state: see state_upgrade.go.
func (r *extractorResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: rawStateUpgrader(r, renameAttributes(map[string]string{"extractor_config": "configuration"})),
	}
}
