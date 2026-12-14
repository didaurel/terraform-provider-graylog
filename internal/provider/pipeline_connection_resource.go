// pipeline_connection_resource.go - Terraform resource for which pipelines
// are connected to a stream.
//
// Graylog stores one connection document per stream — see
// internal/client/pipeline_connections.go's doc comment for the full
// empirical basis. Consequently this resource is keyed by "stream_id", not
// by an opaque server-assigned ID like most other resources here: a stream
// can only ever have one graylog_pipeline_connection managing it, and
// changing stream_id is a RequiresReplace (there's no way to "move" a
// connection document to a different stream; POSTing with a different
// stream_id targets/creates a different document entirely).
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &pipelineConnectionResource{}
	_ resource.ResourceWithConfigure   = &pipelineConnectionResource{}
	_ resource.ResourceWithImportState = &pipelineConnectionResource{}
)

// pipelineConnectionResource implements the graylog_pipeline_connection resource
type pipelineConnectionResource struct {
	client *client.GraylogClient
}

// pipelineConnectionResourceModel maps the Terraform schema to Go types
type pipelineConnectionResourceModel struct {
	ID          types.String `tfsdk:"id"`
	StreamID    types.String `tfsdk:"stream_id"`
	PipelineIDs types.Set    `tfsdk:"pipeline_ids"`
}

// NewPipelineConnectionResource is the constructor called by the provider
func NewPipelineConnectionResource() resource.Resource {
	return &pipelineConnectionResource{}
}

// Metadata sets the resource type name: "graylog_pipeline_connection"
func (r *pipelineConnectionResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_connection"
}

// Schema defines the resource's schema
func (r *pipelineConnectionResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages which pipelines are connected to a stream. Graylog stores one connection document per stream, so this resource is keyed by stream_id, not by an opaque ID — only one graylog_pipeline_connection should manage a given stream_id.",
		Attributes: map[string]schema.Attribute{
			// Server-assigned ID of the underlying connection document.
			// Exposed for visibility only — there is no GET-by-this-ID
			// endpoint (confirmed empirically), so it cannot be used for
			// import; stream_id is the real identifier.
			"id": schema.StringAttribute{
				Description: "Server-assigned ID of the underlying connection document (informational only; not usable for lookups — use stream_id for that, including for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"stream_id": schema.StringAttribute{
				Description: "ID of the stream to connect pipelines to (see graylog_stream)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"pipeline_ids": schema.SetAttribute{
				Description: "IDs of the pipelines connected to this stream (see graylog_pipeline). This is the full set: Graylog's API replaces the whole list on every write, so this provider does too — it does not merge with connections made outside Terraform.",
				Required:    true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *pipelineConnectionResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create sets the stream's pipeline connections
func (r *pipelineConnectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pipelineConnectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pipelineIDs, diags := extractStringSet(ctx, plan.PipelineIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	connection, err := r.client.SetPipelineConnection(ctx, plan.StreamID.ValueString(), pipelineIDs)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating pipeline connection",
			fmt.Sprintf("Could not connect pipelines to stream %s: %s", plan.StreamID.ValueString(), err),
		)
		return
	}

	diags = r.mapConnectionToState(ctx, connection, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *pipelineConnectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state pipelineConnectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	connection, err := r.client.GetPipelineConnection(ctx, state.StreamID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading pipeline connection",
			fmt.Sprintf("Could not read pipeline connections for stream %s: %s", state.StreamID.ValueString(), err),
		)
		return
	}

	if connection == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := r.mapConnectionToState(ctx, connection, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new pipeline_ids set to the API (a full replace, same
// call as Create — see client.SetPipelineConnection's doc comment).
func (r *pipelineConnectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan pipelineConnectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pipelineIDs, diags := extractStringSet(ctx, plan.PipelineIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	connection, err := r.client.SetPipelineConnection(ctx, plan.StreamID.ValueString(), pipelineIDs)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating pipeline connection",
			fmt.Sprintf("Could not update pipeline connections for stream %s: %s", plan.StreamID.ValueString(), err),
		)
		return
	}

	diags = r.mapConnectionToState(ctx, connection, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete disconnects every pipeline from the stream. Graylog has no actual
// delete for this document (confirmed empirically) — an empty
// pipeline_ids list is the closest equivalent, and is what Graylog's own
// UI almost certainly does too.
func (r *pipelineConnectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state pipelineConnectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.SetPipelineConnection(ctx, state.StreamID.ValueString(), []string{}); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting pipeline connection",
			fmt.Sprintf("Could not disconnect pipelines from stream %s: %s", state.StreamID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_pipeline_connection.example <stream_id>`
// — stream_id, not "id" (see Schema's doc comment on "id").
func (r *pipelineConnectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("stream_id"), req, resp)
}

// mapConnectionToState maps API response fields to the Terraform state model.
func (r *pipelineConnectionResource) mapConnectionToState(ctx context.Context, connection *client.PipelineConnection, model *pipelineConnectionResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(connection.ID)
	model.StreamID = types.StringValue(connection.StreamID)

	pipelineIDs, setDiags := types.SetValueFrom(ctx, types.StringType, connection.PipelineIDs)
	diags.Append(setDiags...)
	model.PipelineIDs = pipelineIDs

	return diags
}

// extractStringSet converts a types.Set of strings to []string — same
// purpose as roleResource.extractPermissions, extracted as a package-level
// helper since it's also needed here, outside that type.
func extractStringSet(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if set.IsNull() || set.IsUnknown() {
		return []string{}, diags
	}

	elements := make([]types.String, 0, len(set.Elements()))
	diags.Append(set.ElementsAs(ctx, &elements, false)...)

	values := make([]string, len(elements))
	for i, elem := range elements {
		values[i] = elem.ValueString()
	}

	return values, diags
}
