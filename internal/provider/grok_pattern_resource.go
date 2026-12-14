// grok_pattern_resource.go - Terraform resource for Graylog grok patterns
//
// Graylog addresses grok patterns by an opaque server-assigned ID (not
// name), same reasoning as graylog_index_set — "id" is a real Computed
// attribute here, and import uses that ID.
package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &grokPatternResource{}
	_ resource.ResourceWithConfigure   = &grokPatternResource{}
	_ resource.ResourceWithImportState = &grokPatternResource{}
)

// grokPatternResource implements the graylog_grok_pattern resource
type grokPatternResource struct {
	client *client.GraylogClient
}

// grokPatternResourceModel maps the Terraform schema to Go types
type grokPatternResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Pattern     types.String `tfsdk:"pattern"`
	ContentPack types.String `tfsdk:"content_pack"`
}

// NewGrokPatternResource is the constructor called by the provider
func NewGrokPatternResource() resource.Resource {
	return &grokPatternResource{}
}

// Metadata sets the resource type name: "graylog_grok_pattern"
func (r *grokPatternResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_grok_pattern"
}

// Schema defines the resource's schema
func (r *grokPatternResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog grok pattern, reusable in other grok patterns (as %{NAME}) and in graylog_extractor",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned grok pattern ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// Graylog validates a pattern by checking it can be referenced as
			// %{NAME} — a hyphen in the name breaks that parsing server-side
			// with an opaque "Illegal repetition" 400 (confirmed empirically).
			// Every built-in grok pattern name is uppercase/digits/underscore
			// only, so that's enforced here as a clear plan-time error
			// instead of a confusing apply-time one.
			"name": schema.StringAttribute{
				Description: "Name of the pattern, referenced by other patterns/extractors as %{NAME}. Must contain only letters, digits, and underscores.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[A-Za-z0-9_]+$`),
						"must contain only letters, digits, and underscores (no hyphens or other characters) — Graylog's own %{NAME} reference syntax doesn't tolerate them",
					),
				},
			},
			"pattern": schema.StringAttribute{
				Description: "The grok pattern itself (a regular expression, optionally referencing other patterns via %{OTHER_NAME})",
				Required:    true,
			},
			// Always null for patterns created through this API — only set
			// for patterns bundled via a Graylog content pack (confirmed
			// empirically: every pattern on this instance, built-in or
			// user-created, has content_pack: null). Computed+UseStateForUnknown
			// since it never changes after creation.
			"content_pack": schema.StringAttribute{
				Description: "ID of the content pack this pattern was installed from, if any (always null for patterns managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *grokPatternResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new grok pattern in Graylog
func (r *grokPatternResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan grokPatternResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pattern := &client.GrokPattern{
		Name:    plan.Name.ValueString(),
		Pattern: plan.Pattern.ValueString(),
	}

	created, err := r.client.CreateGrokPattern(ctx, pattern)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating grok pattern",
			fmt.Sprintf("Could not create grok pattern %s: %s", plan.Name.ValueString(), err),
		)
		return
	}

	r.mapGrokPatternToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *grokPatternResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state grokPatternResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pattern, err := r.client.GetGrokPattern(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading grok pattern",
			fmt.Sprintf("Could not read grok pattern %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if pattern == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapGrokPatternToState(pattern, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new name/pattern to the API
func (r *grokPatternResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan grokPatternResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state grokPatternResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pattern := &client.GrokPattern{
		Name:    plan.Name.ValueString(),
		Pattern: plan.Pattern.ValueString(),
	}

	updated, err := r.client.UpdateGrokPattern(ctx, state.ID.ValueString(), pattern)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating grok pattern",
			fmt.Sprintf("Could not update grok pattern %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	r.mapGrokPatternToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the grok pattern from Graylog
func (r *grokPatternResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state grokPatternResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteGrokPattern(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting grok pattern",
			fmt.Sprintf("Could not delete grok pattern %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_grok_pattern.example <id>`
func (r *grokPatternResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// mapGrokPatternToState maps API response fields to the Terraform state model.
func (r *grokPatternResource) mapGrokPatternToState(pattern *client.GrokPattern, model *grokPatternResourceModel) {
	model.ID = types.StringValue(pattern.ID)
	model.Name = types.StringValue(pattern.Name)
	model.Pattern = types.StringValue(pattern.Pattern)
	if pattern.ContentPack == nil {
		model.ContentPack = types.StringNull()
	} else {
		model.ContentPack = types.StringValue(*pattern.ContentPack)
	}
}
