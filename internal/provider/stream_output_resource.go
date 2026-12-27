// stream_output_resource.go - Terraform resource attaching one output to one
// stream (see internal/client/stream_outputs.go for the API behaviour).
//
// One resource per stream/output pair, non-authoritative: outputs attached
// to the same stream outside this resource are left alone. Both IDs are
// RequiresReplace; there is nothing to update in place.
//
// Create refuses a pair that is already attached instead of adopting it:
// Graylog's attach is idempotent, so adopting would be silent, and the
// resource's destroy would then detach something Terraform never created.
// Use import to take over an existing attachment.
package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &streamOutputResource{}
	_ resource.ResourceWithConfigure   = &streamOutputResource{}
	_ resource.ResourceWithImportState = &streamOutputResource{}
	_ resource.ResourceWithIdentity    = &streamOutputResource{}
)

type streamOutputResource struct {
	client *client.GraylogClient
}

type streamOutputResourceModel struct {
	ID       types.String `tfsdk:"id"`
	StreamID types.String `tfsdk:"stream_id"`
	OutputID types.String `tfsdk:"output_id"`
}

// NewStreamOutputResource is the constructor called by the provider
func NewStreamOutputResource() resource.Resource {
	return &streamOutputResource{}
}

// Metadata sets the resource type name: "graylog_stream_output"
func (r *streamOutputResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_stream_output"
}

// Schema defines the resource's schema
func (r *streamOutputResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Attaches an output to a stream: messages routed into the stream are forwarded to the output. One resource per stream/output pair; outputs attached to the same stream outside this resource are left untouched. Creating a pair that is already attached fails: import it instead. Deleting the stream or the output removes the attachment on Graylog's side.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Composite identifier \"<stream_id>/<output_id>\"",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"stream_id": schema.StringAttribute{
				Description: "ID of the stream (see graylog_stream)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"output_id": schema.StringAttribute{
				Description: "ID of the output to attach (see graylog_output)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *streamOutputResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create attaches the output to the stream
func (r *streamOutputResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan streamOutputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	streamID, outputID := plan.StreamID.ValueString(), plan.OutputID.ValueString()
	attached, err := r.client.ListStreamOutputIDs(ctx, streamID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading stream outputs",
			fmt.Sprintf("Could not list outputs of stream %s: %s", streamID, err),
		)
		return
	}
	if slices.Contains(attached, outputID) {
		resp.Diagnostics.AddError(
			"Output already attached to stream",
			fmt.Sprintf("Output %s is already attached to stream %s. To manage this attachment with Terraform, import it: terraform import <address> %s", outputID, streamID, streamOutputID(streamID, outputID)),
		)
		return
	}

	if err := r.client.AttachStreamOutput(ctx, streamID, outputID); err != nil {
		resp.Diagnostics.AddError(
			"Error attaching output to stream",
			fmt.Sprintf("Could not attach output %s to stream %s: %s", outputID, streamID, err),
		)
		return
	}

	plan.ID = types.StringValue(streamOutputID(streamID, outputID))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(streamOutputIdentity.set(ctx, resp.Identity, plan.StreamID.ValueString(), plan.OutputID.ValueString())...)
}

// Read removes the resource from state if the stream is gone or the output
// is no longer attached to it.
func (r *streamOutputResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state streamOutputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	streamID, outputID := state.StreamID.ValueString(), state.OutputID.ValueString()
	outputIDs, err := r.client.ListStreamOutputIDs(ctx, streamID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading stream outputs",
			fmt.Sprintf("Could not list outputs of stream %s: %s", streamID, err),
		)
		return
	}

	// nil means the stream doesn't exist
	if !slices.Contains(outputIDs, outputID) {
		streamOutputIdentity.remove(ctx, resp, streamID, outputID)
		return
	}

	state.ID = types.StringValue(streamOutputID(streamID, outputID))
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(streamOutputIdentity.set(ctx, resp.Identity, state.StreamID.ValueString(), state.OutputID.ValueString())...)
}

// Update is never called: every attribute is RequiresReplace or Computed.
func (r *streamOutputResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Unexpected update",
		"graylog_stream_output has no updatable attributes; this is a provider bug.",
	)
}

// Delete detaches the output from the stream
func (r *streamOutputResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state streamOutputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	streamID, outputID := state.StreamID.ValueString(), state.OutputID.ValueString()
	if err := r.client.DetachStreamOutput(ctx, streamID, outputID); err != nil {
		resp.Diagnostics.AddError(
			"Error detaching output from stream",
			fmt.Sprintf("Could not detach output %s from stream %s: %s", outputID, streamID, err),
		)
	}
}

var streamOutputIdentity = compositeIdentity{
	parentAttr: "stream_id", parentDesc: "ID of the stream.",
	childAttr: "output_id", childDesc: "ID of the output attached to it.",
}

func (r *streamOutputResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = streamOutputIdentity.schema()
}

// ImportState accepts `<stream_id>/<output_id>` or, with
// Terraform/OpenTofu 1.12+, an identity with stream_id and output_id.
func (r *streamOutputResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	streamID, outputID, diags := streamOutputIdentity.importIDs(ctx, req)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), streamOutputID(streamID, outputID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("stream_id"), streamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("output_id"), outputID)...)
	resp.Diagnostics.Append(streamOutputIdentity.set(ctx, resp.Identity, streamID, outputID)...)
}

func streamOutputID(streamID, outputID string) string {
	return streamID + "/" + outputID
}
