// pipeline_rule_resource.go - Terraform resource for Graylog pipeline rules
//
// Graylog addresses pipeline rules by an opaque server-assigned ID, same as
// graylog_grok_pattern/graylog_index_set. Unlike those two, "title" is
// mutable in place (confirmed empirically: a PUT with a new title succeeds,
// no RequiresReplace needed) and "description" is genuinely nullable rather
// than padded to "" by Graylog — see internal/client/pipeline_rules.go's
// doc comment for the empirical basis of both.
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &pipelineRuleResource{}
	_ resource.ResourceWithConfigure   = &pipelineRuleResource{}
	_ resource.ResourceWithImportState = &pipelineRuleResource{}
	_ resource.ResourceWithModifyPlan  = &pipelineRuleResource{}
)

// pipelineRuleResource implements the graylog_pipeline_rule resource
type pipelineRuleResource struct {
	client *client.GraylogClient
}

// pipelineRuleResourceModel maps the Terraform schema to Go types
type pipelineRuleResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
	Source      types.String `tfsdk:"source"`
	CreatedAt   types.String `tfsdk:"created_at"`
	ModifiedAt  types.String `tfsdk:"modified_at"`
	Scope       types.String `tfsdk:"scope"`
}

// NewPipelineRuleResource is the constructor called by the provider
func NewPipelineRuleResource() resource.Resource {
	return &pipelineRuleResource{}
}

// Metadata sets the resource type name: "graylog_pipeline_rule"
func (r *pipelineRuleResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_rule"
}

// Schema defines the resource's schema
func (r *pipelineRuleResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog pipeline rule, referenced by graylog_pipeline stages by title",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned pipeline rule ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// Computed, NOT settable: Graylog derives the real title from
			// the `rule "NAME"` line inside source, overwriting whatever a
			// "title" field in the request says (confirmed empirically —
			// see client.PipelineRule's doc comment). A Required title here
			// would make Create fail with "Provider produced inconsistent
			// result" the moment it ever differed from the source's own
			// name — change the rule's name by editing source, not a
			// separate attribute. Titles are enforced unique by a MongoDB
			// index; a duplicate surfaces as a raw HTTP 500 (write error),
			// not a clean 400 — Graylog doesn't pre-validate this.
			"title": schema.StringAttribute{
				Description: "Title of the rule (read-only — derived by Graylog from the `rule \"NAME\"` line inside source, not settable here). Shown at plan time whenever source starts with that exact form; otherwise \"(known after apply)\" as usual. Must be unique across all pipeline rules (a duplicate fails with an opaque Graylog write error, not a clear validation message).",
				Computed:    true,
			},
			// Optional only, NOT Computed+Default — Graylog genuinely
			// preserves null here (confirmed: omitted on create -> null,
			// not ""), unlike every other resource in this provider.
			"description": schema.StringAttribute{
				Description: "Description of the rule. Left null if not set (Graylog does not default this to an empty string, unlike most other resources here).",
				Optional:    true,
			},
			"source": schema.StringAttribute{
				Description: "The rule's source in the Graylog Pipeline Rule Language (GRL), e.g. 'rule \"my_rule\"\\nwhen\\n  true\\nthen\\nend'. An invalid source is rejected at apply time with Graylog's own syntax/semantic error details.",
				Required:    true,
			},
			// UseStateForUnknown: this never changes after creation (unlike
			// modified_at, which the server updates on every write — no
			// UseStateForUnknown on that one, confirmed empirically).
			"created_at": schema.StringAttribute{
				Description: "Timestamp the rule was created at (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"modified_at": schema.StringAttribute{
				Description: "Timestamp the rule was last modified at (computed by Graylog, changes on every update)",
				Computed:    true,
			},
			"scope": schema.StringAttribute{
				Description: "Graylog's internal scope for this rule (computed; always \"DEFAULT\" for rules managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *pipelineRuleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new pipeline rule in Graylog
func (r *pipelineRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pipelineRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Title is intentionally not set — it's derived by Graylog from the
	// `rule "NAME"` line inside Source (see client.PipelineRule's doc
	// comment), there's nothing meaningful to send here.
	rule := &client.PipelineRule{
		Description: stringPtrOrNil(plan.Description),
		Source:      plan.Source.ValueString(),
	}

	created, err := r.client.CreatePipelineRule(ctx, rule)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating pipeline rule",
			fmt.Sprintf("Could not create pipeline rule %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	r.mapPipelineRuleToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *pipelineRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state pipelineRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule, err := r.client.GetPipelineRule(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading pipeline rule",
			fmt.Sprintf("Could not read pipeline rule %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if rule == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapPipelineRuleToState(rule, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new title/description/source to the API. This is a full
// replace (see client.UpdatePipelineRule's doc comment): a null Description
// in the plan clears an existing one.
func (r *pipelineRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan pipelineRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state pipelineRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Title is intentionally not set — see Create.
	rule := &client.PipelineRule{
		Description: stringPtrOrNil(plan.Description),
		Source:      plan.Source.ValueString(),
	}

	updated, err := r.client.UpdatePipelineRule(ctx, state.ID.ValueString(), rule)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating pipeline rule",
			fmt.Sprintf("Could not update pipeline rule %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	r.mapPipelineRuleToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the pipeline rule from Graylog
func (r *pipelineRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state pipelineRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeletePipelineRule(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting pipeline rule",
			fmt.Sprintf("Could not delete pipeline rule %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_pipeline_rule.example <id>`
func (r *pipelineRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ModifyPlan derives title from source's `rule "NAME"` line, when
// possible, so a source change shows the real new title at plan time
// instead of always "(known after apply)" — see deriveTitleFromSource's
// doc comment for why a non-match is left alone rather than guessed.
func (r *pipelineRuleResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Destroy: no plan to modify.
	if req.Plan.Raw.IsNull() {
		return
	}

	var source types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("source"), &source)...)
	if resp.Diagnostics.HasError() || source.IsUnknown() || source.IsNull() {
		return
	}

	title, ok := deriveTitleFromSource(ruleTitleFromSourceRegex, source.ValueString())
	if !ok {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("title"), types.StringValue(title))...)
}

// mapPipelineRuleToState maps API response fields to the Terraform state model.
func (r *pipelineRuleResource) mapPipelineRuleToState(rule *client.PipelineRule, model *pipelineRuleResourceModel) {
	model.ID = types.StringValue(rule.ID)
	model.Title = types.StringValue(rule.Title)
	if rule.Description == nil {
		model.Description = types.StringNull()
	} else {
		model.Description = types.StringValue(*rule.Description)
	}
	model.Source = types.StringValue(rule.Source)
	model.CreatedAt = types.StringValue(normalizeTimestamp(rule.CreatedAt))
	model.ModifiedAt = types.StringValue(normalizeTimestamp(rule.ModifiedAt))
	model.Scope = types.StringValue(rule.Scope)
}

// stringPtrOrNil converts a types.String to *string, nil for null/unknown —
// used so an unset/null Description is OMITTED from the JSON body entirely
// (via the `omitempty` tag on client.PipelineRule.Description), which is
// what actually clears it server-side (see package doc comment).
func stringPtrOrNil(s types.String) *string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	v := s.ValueString()
	return &v
}
