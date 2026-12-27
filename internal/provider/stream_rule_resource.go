// stream_rule_resource.go - Terraform resource for Graylog stream rules
//
// A stream rule is its own resource (not a nested block on graylog_stream)
// because it has its own server-assigned ID and its own lifecycle in the
// API (dedicated /streams/{id}/rules/{id} endpoints) — matching how
// Graylog itself models it, and how most Terraform providers handle a
// parent/child pair like this (e.g. a security group and its rules).
//
// Import uses a composite ID ("stream_id/rule_id") since a rule only
// exists in the context of its stream.
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                = &streamRuleResource{}
	_ resource.ResourceWithConfigure   = &streamRuleResource{}
	_ resource.ResourceWithImportState = &streamRuleResource{}
	_ resource.ResourceWithIdentity    = &streamRuleResource{}
)

// streamRuleResource implements the graylog_stream_rule resource
type streamRuleResource struct {
	client *client.GraylogClient
}

// streamRuleResourceModel maps the Terraform schema to Go types.
type streamRuleResourceModel struct {
	ID          types.String `tfsdk:"id"`
	StreamID    types.String `tfsdk:"stream_id"`
	Field       types.String `tfsdk:"field"`
	Type        types.Int64  `tfsdk:"type"`
	Value       types.String `tfsdk:"value"`
	Inverted    types.Bool   `tfsdk:"inverted"`
	Description types.String `tfsdk:"description"`
}

// NewStreamRuleResource is the constructor called by the provider
func NewStreamRuleResource() resource.Resource {
	return &streamRuleResource{}
}

// Metadata sets the resource type name: "graylog_stream_rule"
func (r *streamRuleResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_stream_rule"
}

// Schema defines the attributes available in the .tf file.
func (r *streamRuleResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a single matching rule on a Graylog stream",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned rule ID",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"stream_id": schema.StringAttribute{
				Description: "ID of the stream this rule belongs to (see graylog_stream)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// A rule only exists within its stream's own
					// /streams/{id}/rules/{id} endpoint — there's no API
					// to move a rule to a different stream.
					stringplanmodifier.RequiresReplace(),
				},
			},
			"field": schema.StringAttribute{
				Description: "Message field this rule matches against (e.g. 'facility', 'source')",
				Required:    true,
			},
			// Graylog's own numeric rule type code, used as-is rather than
			// re-mapped to names, to stay a 1:1 match with the wire format.
			"type": schema.Int64Attribute{
				Description: "Rule type: 1 = exact match, 2 = regex, 3 = greater than, 4 = smaller than, 5 = field presence, 6 = contains, 7 = always match, 8 = match input",
				Required:    true,
				Validators: []validator.Int64{
					int64validator.Between(1, 8),
				},
			},
			// Computed: Graylog always returns a value (an empty string if
			// not applicable to the rule type) — see graylog_role's
			// description for why this needs Computed too.
			"value": schema.StringAttribute{
				Description: "Value to match against (not used for type 5 'field presence' or type 7 'always match'). Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"inverted": schema.BoolAttribute{
				Description: "Whether the rule's match result is negated",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the rule. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *streamRuleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create builds a StreamRule from the plan and calls the API to create it
func (r *streamRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan streamRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule := &client.StreamRule{
		Field:       plan.Field.ValueString(),
		Type:        plan.Type.ValueInt64(),
		Value:       plan.Value.ValueString(),
		Inverted:    plan.Inverted.ValueBool(),
		Description: descriptionValue(plan.Description),
	}

	created, err := r.client.CreateStreamRule(ctx, plan.StreamID.ValueString(), rule)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating stream rule",
			fmt.Sprintf("Could not create rule on stream %s: %s", plan.StreamID.ValueString(), err),
		)
		return
	}

	r.mapStreamRuleToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(streamRuleIdentity.set(ctx, resp.Identity, plan.StreamID.ValueString(), plan.ID.ValueString())...)
}

// Read fetches the current rule from Graylog and updates the Terraform state
func (r *streamRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state streamRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule, err := r.client.GetStreamRule(ctx, state.StreamID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading stream rule",
			fmt.Sprintf("Could not read rule %s on stream %s: %s", state.ID.ValueString(), state.StreamID.ValueString(), err),
		)
		return
	}

	if rule == nil {
		streamRuleIdentity.remove(ctx, resp, state.StreamID.ValueString(), state.ID.ValueString())
		return
	}

	r.mapStreamRuleToState(rule, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(streamRuleIdentity.set(ctx, resp.Identity, state.StreamID.ValueString(), state.ID.ValueString())...)
}

// Update sends the new attribute values to the API
func (r *streamRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan streamRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state streamRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule := &client.StreamRule{
		Field:       plan.Field.ValueString(),
		Type:        plan.Type.ValueInt64(),
		Value:       plan.Value.ValueString(),
		Inverted:    plan.Inverted.ValueBool(),
		Description: descriptionValue(plan.Description),
	}

	updated, err := r.client.UpdateStreamRule(ctx, state.StreamID.ValueString(), state.ID.ValueString(), rule)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating stream rule",
			fmt.Sprintf("Could not update rule %s on stream %s: %s", state.ID.ValueString(), state.StreamID.ValueString(), err),
		)
		return
	}

	r.mapStreamRuleToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(streamRuleIdentity.set(ctx, resp.Identity, plan.StreamID.ValueString(), plan.ID.ValueString())...)
}

// Delete removes the rule from the stream
func (r *streamRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state streamRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteStreamRule(ctx, state.StreamID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting stream rule",
			fmt.Sprintf("Could not delete rule %s on stream %s: %s", state.ID.ValueString(), state.StreamID.ValueString(), err),
		)
	}
}

var streamRuleIdentity = compositeIdentity{
	parentAttr: "stream_id", parentDesc: "ID of the stream the rule belongs to.",
	childAttr: "rule_id", childDesc: "ID of the rule.",
}

func (r *streamRuleResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = streamRuleIdentity.schema()
}

// ImportState accepts `<stream_id>/<rule_id>` or, with Terraform/OpenTofu
// 1.12+, an identity with stream_id and rule_id.
func (r *streamRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	streamID, ruleID, diags := streamRuleIdentity.importIDs(ctx, req)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("stream_id"), streamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ruleID)...)
	resp.Diagnostics.Append(streamRuleIdentity.set(ctx, resp.Identity, streamID, ruleID)...)
}

// mapStreamRuleToState maps API response fields to the Terraform state model.
func (r *streamRuleResource) mapStreamRuleToState(rule *client.StreamRule, model *streamRuleResourceModel) {
	model.ID = types.StringValue(rule.ID)
	model.StreamID = types.StringValue(rule.StreamID)
	model.Field = types.StringValue(rule.Field)
	model.Type = types.Int64Value(rule.Type)
	model.Value = types.StringValue(rule.Value)
	model.Inverted = types.BoolValue(rule.Inverted)
	model.Description = types.StringValue(rule.Description)
}
