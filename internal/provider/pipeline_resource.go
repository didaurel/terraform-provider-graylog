// pipeline_resource.go - Terraform resource for Graylog pipelines
//
// Same design as graylog_pipeline_rule (see that file's doc comment): an
// opaque server-assigned ID, a mutable (non-unique-enforced-cleanly) title,
// a genuinely nullable description, and a raw "source" string in Graylog's
// own DSL that this provider does not parse or validate itself.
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
	_ resource.Resource                = &pipelineResource{}
	_ resource.ResourceWithConfigure   = &pipelineResource{}
	_ resource.ResourceWithImportState = &pipelineResource{}
	_ resource.ResourceWithModifyPlan  = &pipelineResource{}
)

// pipelineResource implements the graylog_pipeline resource
type pipelineResource struct {
	client *client.GraylogClient
}

// pipelineResourceModel maps the Terraform schema to Go types
type pipelineResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
	Source      types.String `tfsdk:"source"`
	CreatedAt   types.String `tfsdk:"created_at"`
	ModifiedAt  types.String `tfsdk:"modified_at"`
	Scope       types.String `tfsdk:"scope"`
}

// NewPipelineResource is the constructor called by the provider
func NewPipelineResource() resource.Resource {
	return &pipelineResource{}
}

// Metadata sets the resource type name: "graylog_pipeline"
func (r *pipelineResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline"
}

// Schema defines the resource's schema
func (r *pipelineResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog pipeline",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned pipeline ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// Computed, NOT settable: Graylog derives the real title from
			// the `pipeline "NAME"` line inside source, overwriting
			// whatever "title" was sent (confirmed empirically — same
			// behavior, and same bug if left Required, as
			// graylog_pipeline_rule's title; see client.Pipeline's doc
			// comment). Titles are enforced unique by a MongoDB index; a
			// duplicate surfaces as a raw HTTP 500 (write error), not a
			// clean 400.
			"title": schema.StringAttribute{
				Description: "Title of the pipeline (read-only — derived by Graylog from the `pipeline \"NAME\"` line inside source, not settable here). Shown at plan time whenever source starts with that exact form; otherwise \"(known after apply)\" as usual. Must be unique across all pipelines (a duplicate fails with an opaque Graylog write error, not a clear validation message).",
				Computed:    true,
			},
			// Optional only, NOT Computed+Default — same as
			// graylog_pipeline_rule's description, Graylog genuinely
			// preserves null here.
			"description": schema.StringAttribute{
				Description: "Description of the pipeline. Left null if not set (Graylog does not default this to an empty string, unlike most other resources here).",
				Optional:    true,
			},
			// Graylog does NOT validate that rule titles referenced inside
			// `source` actually exist (confirmed empirically: a stage
			// referencing a nonexistent rule title is accepted with no
			// error, and only fails silently at message-processing time) —
			// referencing a graylog_pipeline_rule's title attribute in this
			// string still gives Terraform a correct dependency/ordering
			// via normal interpolation, it just isn't validated by Graylog
			// itself the way the source's own syntax is.
			"source": schema.StringAttribute{
				Description: "The pipeline's source in Graylog's pipeline DSL, e.g. 'pipeline \"my_pipeline\"\\nstage 0 match either\\nrule \"my_rule\"\\nend'. A syntactically invalid source is rejected at apply time, but a rule title that doesn't exist is NOT validated by Graylog and will simply never match.",
				Required:    true,
			},
			// UseStateForUnknown: this never changes after creation (unlike
			// modified_at — same reasoning as graylog_pipeline_rule).
			"created_at": schema.StringAttribute{
				Description: "Timestamp the pipeline was created at (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"modified_at": schema.StringAttribute{
				Description: "Timestamp the pipeline was last modified at (computed by Graylog, changes on every update)",
				Computed:    true,
			},
			"scope": schema.StringAttribute{
				Description: "Graylog's internal scope for this pipeline (computed; always \"DEFAULT\" for pipelines managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *pipelineResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new pipeline in Graylog
func (r *pipelineResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pipelineResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Title is intentionally not set — it's derived by Graylog from the
	// `pipeline "NAME"` line inside Source (see client.Pipeline's doc
	// comment), there's nothing meaningful to send here.
	pipeline := &client.Pipeline{
		Description: stringPtrOrNil(plan.Description),
		Source:      plan.Source.ValueString(),
	}

	created, err := r.client.CreatePipeline(ctx, pipeline)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating pipeline",
			fmt.Sprintf("Could not create pipeline %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	r.mapPipelineToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *pipelineResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state pipelineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pipeline, err := r.client.GetPipeline(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading pipeline",
			fmt.Sprintf("Could not read pipeline %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if pipeline == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapPipelineToState(pipeline, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new title/description/source to the API. This is a full
// replace: a null Description in the plan clears an existing one.
func (r *pipelineResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan pipelineResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state pipelineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Title is intentionally not set — see Create.
	pipeline := &client.Pipeline{
		Description: stringPtrOrNil(plan.Description),
		Source:      plan.Source.ValueString(),
	}

	updated, err := r.client.UpdatePipeline(ctx, state.ID.ValueString(), pipeline)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating pipeline",
			fmt.Sprintf("Could not update pipeline %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	r.mapPipelineToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the pipeline from Graylog
func (r *pipelineResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state pipelineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeletePipeline(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting pipeline",
			fmt.Sprintf("Could not delete pipeline %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_pipeline.example <id>`
func (r *pipelineResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ModifyPlan derives title from source's `pipeline "NAME"` line — see
// graylog_pipeline_rule's identical ModifyPlan for the full reasoning.
func (r *pipelineResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Destroy: no plan to modify.
	if req.Plan.Raw.IsNull() {
		return
	}

	var source types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("source"), &source)...)
	if resp.Diagnostics.HasError() || source.IsUnknown() || source.IsNull() {
		return
	}

	title, ok := deriveTitleFromSource(pipelineTitleFromSourceRegex, source.ValueString())
	if !ok {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("title"), types.StringValue(title))...)
}

// mapPipelineToState maps API response fields to the Terraform state model.
func (r *pipelineResource) mapPipelineToState(pipeline *client.Pipeline, model *pipelineResourceModel) {
	model.ID = types.StringValue(pipeline.ID)
	model.Title = types.StringValue(pipeline.Title)
	if pipeline.Description == nil {
		model.Description = types.StringNull()
	} else {
		model.Description = types.StringValue(*pipeline.Description)
	}
	model.Source = types.StringValue(pipeline.Source)
	model.CreatedAt = types.StringValue(normalizeTimestamp(pipeline.CreatedAt))
	model.ModifiedAt = types.StringValue(normalizeTimestamp(pipeline.ModifiedAt))
	model.Scope = types.StringValue(pipeline.Scope)
}
