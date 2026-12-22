// output_resource.go - Terraform resource for Graylog outputs (see
// internal/client/outputs.go's doc comment for the full empirical basis,
// including why there is no way to attach one to a stream).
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &outputResource{}
	_ resource.ResourceWithConfigure   = &outputResource{}
	_ resource.ResourceWithImportState = &outputResource{}
)

// outputResource implements the graylog_output resource
type outputResource struct {
	client *client.GraylogClient
}

// outputResourceModel maps the Terraform schema to Go types
type outputResourceModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Type          types.String         `tfsdk:"type"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
	CreatorUserID types.String         `tfsdk:"creator_user_id"`
	CreatedAt     types.String         `tfsdk:"created_at"`
	ContentPack   types.String         `tfsdk:"content_pack"`
}

// NewOutputResource is the constructor called by the provider
func NewOutputResource() resource.Resource {
	return &outputResource{}
}

// Metadata sets the resource type name: "graylog_output"
func (r *outputResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_output"
}

// Schema defines the resource's schema
func (r *outputResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog output (a message forwarding destination — GELF, TCP/UDP, syslog, or an Enterprise type). There is no way to attach an output to a stream through Graylog's REST API in this version (confirmed empirically, including against this version's own Swagger docs) — an output created here exists standalone.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned output ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the output",
				Required:    true,
			},
			"type": schema.StringAttribute{
				Description: "Fully qualified Java class name of the output type (e.g. 'org.graylog2.outputs.GelfOutput') — see GET /system/outputs/available on your instance for every type installed, including Enterprise ones",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// Changing the output type means a fundamentally
					// different configuration shape, same reasoning as
					// graylog_input's "type".
					stringplanmodifier.RequiresReplace(),
				},
			},
			// Unlike graylog_input/graylog_lookup_data_adapter/
			// graylog_lookup_cache, Graylog does NOT validate this against
			// the type's schema at all (confirmed empirically: an empty
			// configuration is accepted with no error) — an invalid or
			// incomplete config simply won't work at runtime, with no
			// apply-time feedback. Marked sensitive since several output
			// types' config fields are flagged "is_sensitive" by Graylog
			// itself (confirmed via GET /system/outputs/available, e.g.
			// mTLS private key fields) — there's no is_encrypted-per-field
			// split like graylog_input has, so the whole map is Sensitive.
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object (use jsonencode(...)). Keys vary entirely by type and are NOT validated by Graylog at apply time — see GET /system/outputs/available on your instance for each type's real field names. Marked sensitive since some types' config carries credentials.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
				Sensitive:   true,
			},
			// UseStateForUnknown: creator never changes after creation.
			// Unlike graylog_input (see input_resource.go), verified with
			// two identities (2026-12-21): an output updated by a different
			// user than its creator keeps its original creator_user_id and
			// created_at unchanged.
			"creator_user_id": schema.StringAttribute{
				Description: "ID of the user that created the output (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the output was created at (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"content_pack": schema.StringAttribute{
				Description: "ID of the content pack this output was installed from, if any (always null for outputs managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *outputResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new output in Graylog
func (r *outputResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan outputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var configuration map[string]interface{}
	if err := json.Unmarshal([]byte(plan.Configuration.ValueString()), &configuration); err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}

	created, err := r.client.CreateOutput(ctx, plan.Title.ValueString(), plan.Type.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating output",
			fmt.Sprintf("Could not create output %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	diags := r.mapOutputToState(created, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current output from Graylog and updates the Terraform state
func (r *outputResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state outputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	output, err := r.client.GetOutput(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading output",
			fmt.Sprintf("Could not read output %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if output == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := r.mapOutputToState(output, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new title/configuration to the API
func (r *outputResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan outputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state outputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var configuration map[string]interface{}
	if err := json.Unmarshal([]byte(plan.Configuration.ValueString()), &configuration); err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}

	updated, err := r.client.UpdateOutput(ctx, state.ID.ValueString(), plan.Title.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating output",
			fmt.Sprintf("Could not update output %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := r.mapOutputToState(updated, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the output from Graylog
func (r *outputResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state outputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteOutput(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting output",
			fmt.Sprintf("Could not delete output %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_output.example <id>`
func (r *outputResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// mapOutputToState maps API response fields to the Terraform state model.
func (r *outputResource) mapOutputToState(output *client.Output, model *outputResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(output.ID)
	model.Title = types.StringValue(output.Title)
	model.Type = types.StringValue(output.Type)
	model.CreatorUserID = types.StringValue(output.CreatorUserID)
	model.CreatedAt = types.StringValue(normalizeTimestamp(output.CreatedAt))

	if output.ContentPack == nil {
		model.ContentPack = types.StringNull()
	} else {
		model.ContentPack = types.StringValue(*output.ContentPack)
	}

	// The plan (Create/Update) or prior state (Read) is the reference:
	// keep only the keys the user wrote, so server-side defaults Graylog
	// may echo back don't cause an "inconsistent result after apply" or a
	// permanent diff (see config_filter.go). On import there's no
	// reference yet, so every non-null key is kept.
	filtered := filterToReference(output.Configuration, model.Configuration, func() (map[string]bool, bool) {
		return nonNullKeys(output.Configuration), true
	})

	configJSON, err := json.Marshal(filtered)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}
