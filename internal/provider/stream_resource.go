// stream_resource.go - Terraform resource for Graylog streams
//
// Implements the full CRUD lifecycle. Like graylog_index_set, Graylog
// addresses streams by an opaque server-assigned ID, so "id" is a real
// Computed attribute and import uses that ID.
//
// Stream rules and attached outputs are separate resources
// (graylog_stream_rule, graylog_stream_output) — this resource manages the
// stream's own routing config
// (title, description, index_set_id, matching_type,
// remove_matches_from_default_stream) plus its paused/active state via
// "enabled" (Graylog creates new streams paused — see
// internal/client/streams.go — this resource resumes/pauses to match the
// configured "enabled" value, defaulting to active).
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                 = &streamResource{}
	_ resource.ResourceWithConfigure    = &streamResource{}
	_ resource.ResourceWithImportState  = &streamResource{}
	_ resource.ResourceWithUpgradeState = &streamResource{}
)

// streamResource implements the graylog_stream resource
type streamResource struct {
	client *client.GraylogClient
}

// streamResourceModel maps the Terraform schema to Go types.
type streamResourceModel struct {
	ID                             types.String `tfsdk:"id"`
	Title                          types.String `tfsdk:"title"`
	Description                    types.String `tfsdk:"description"`
	IndexSetID                     types.String `tfsdk:"index_set_id"`
	MatchingType                   types.String `tfsdk:"matching_type"`
	RemoveMatchesFromDefaultStream types.Bool   `tfsdk:"remove_matches_from_default_stream"`
	Enabled                        types.Bool   `tfsdk:"enabled"`
	CreatorUserID                  types.String `tfsdk:"creator_user_id"`
	CreatedAt                      types.String `tfsdk:"created_at"`
	Default                        types.Bool   `tfsdk:"default"`
	Editable                       types.Bool   `tfsdk:"editable"`
}

// NewStreamResource is the constructor called by the provider
func NewStreamResource() resource.Resource {
	return &streamResource{}
}

// Metadata sets the resource type name: "graylog_stream"
func (r *streamResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_stream"
}

// Schema defines the attributes available in the .tf file.
func (r *streamResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 (0.2.0): attribute renames, see UpgradeState.
		Version:     1,
		Description: "Manages a Graylog stream. Created streams are activated automatically (Graylog creates new streams in a paused state).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned stream ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the stream",
				Required:    true,
			},
			// Computed: Graylog always returns a description (an empty
			// string if none was set) — see graylog_role's description for
			// why this needs Computed too.
			"description": schema.StringAttribute{
				Description: "Description of the stream. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"index_set_id": schema.StringAttribute{
				Description: "ID of the index set this stream routes messages to (see graylog_index_set)",
				Required:    true,
			},
			"matching_type": schema.StringAttribute{
				Description: "How stream rules combine: 'AND' or 'OR'",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.OneOf("AND", "OR"),
				},
			},
			"remove_matches_from_default_stream": schema.BoolAttribute{
				Description: "Whether messages matching this stream are removed from the default stream",
				Required:    true,
			},
			// Graylog creates every new stream paused regardless of what's
			// sent on create (confirmed empirically) — this provider
			// resumes/pauses it right after to match this value. Default
			// true (active) preserves the "always activate on create"
			// behavior for anyone not setting it explicitly.
			"enabled": schema.BoolAttribute{
				Description: "Whether the stream is active. false pauses it (stops routing messages into it, independent of destroying it). Defaults to true.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			// UseStateForUnknown: neither of these ever changes after
			// creation, so there's no reason for every subsequent plan to
			// show them as "(known after apply)". Unlike graylog_input (see
			// input_resource.go), verified with two identities (2026-12-21):
			// a stream updated by a different user than its creator keeps
			// its original creator_user_id and created_at unchanged.
			"creator_user_id": schema.StringAttribute{
				Description: "ID of the user that created the stream (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the stream was created at (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"default": schema.BoolAttribute{
				Description: "Whether this is Graylog's built-in default stream (computed by Graylog)",
				Computed:    true,
			},
			"editable": schema.BoolAttribute{
				Description: "Whether the stream can be edited (computed by Graylog; false for built-in streams)",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *streamResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create builds a Stream from the plan, creates it, and activates it
func (r *streamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan streamResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	stream := &client.Stream{
		Title:                          plan.Title.ValueString(),
		Description:                    descriptionValue(plan.Description),
		IndexSetID:                     plan.IndexSetID.ValueString(),
		MatchingType:                   plan.MatchingType.ValueString(),
		RemoveMatchesFromDefaultStream: plan.RemoveMatchesFromDefaultStream.ValueBool(),
	}

	created, err := r.client.CreateStream(ctx, stream)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating stream",
			fmt.Sprintf("Could not create stream %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	// Record the id as soon as the stream itself exists — if ResumeStream
	// below fails, the stream is still tracked in state (and gets marked
	// tainted/replaced) instead of becoming an orphan Terraform doesn't
	// know about, which would otherwise cause a duplicate on the next
	// apply. Same reasoning applies to graylog_input's Create.
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Graylog creates every stream paused — only resume if the plan wants
	// it active (the default). If enabled = false was requested, it's
	// already in that state, nothing to do.
	if plan.Enabled.ValueBool() {
		if err := r.client.ResumeStream(ctx, created.ID); err != nil {
			resp.Diagnostics.AddError(
				"Error activating stream",
				fmt.Sprintf("Stream %s was created but could not be activated: %s", created.ID, err),
			)
			return
		}
		created, err = r.client.GetStream(ctx, created.ID)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error reading stream after activation",
				fmt.Sprintf("Could not re-read stream %s: %s", created.ID, err),
			)
			return
		}
	}

	r.mapStreamToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current stream from Graylog and updates the Terraform state
func (r *streamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state streamResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	stream, err := r.client.GetStream(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading stream",
			fmt.Sprintf("Could not read stream %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if stream == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapStreamToState(stream, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *streamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan streamResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state streamResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	stream := &client.Stream{
		Title:                          plan.Title.ValueString(),
		Description:                    descriptionValue(plan.Description),
		IndexSetID:                     plan.IndexSetID.ValueString(),
		MatchingType:                   plan.MatchingType.ValueString(),
		RemoveMatchesFromDefaultStream: plan.RemoveMatchesFromDefaultStream.ValueBool(),
	}

	updated, err := r.client.UpdateStream(ctx, state.ID.ValueString(), stream)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating stream",
			fmt.Sprintf("Could not update stream %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	// enabled isn't a field UpdateStream's PUT body actually changes (see
	// CreateStream's doc comment) — it's driven by the dedicated
	// resume/pause endpoints, only called when the desired value differs
	// from what's already in Graylog.
	// Enabled == Disabled means the desired and actual states differ.
	if plan.Enabled.ValueBool() == updated.Disabled {
		if plan.Enabled.ValueBool() {
			err = r.client.ResumeStream(ctx, state.ID.ValueString())
		} else {
			err = r.client.PauseStream(ctx, state.ID.ValueString())
		}
		if err != nil {
			resp.Diagnostics.AddError(
				"Error changing stream pause state",
				fmt.Sprintf("Could not change paused state for stream %s: %s", state.ID.ValueString(), err),
			)
			return
		}
		updated, err = r.client.GetStream(ctx, state.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error reading stream after changing pause state",
				fmt.Sprintf("Could not re-read stream %s: %s", state.ID.ValueString(), err),
			)
			return
		}
	}

	r.mapStreamToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the stream from Graylog
func (r *streamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state streamResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteStream(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting stream",
			fmt.Sprintf("Could not delete stream %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_stream.example <id>`
func (r *streamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// mapStreamToState maps API response fields to the Terraform state model.
func (r *streamResource) mapStreamToState(stream *client.Stream, model *streamResourceModel) {
	model.ID = types.StringValue(stream.ID)
	model.Title = types.StringValue(stream.Title)
	model.Description = types.StringValue(stream.Description)
	model.IndexSetID = types.StringValue(stream.IndexSetID)
	model.MatchingType = types.StringValue(stream.MatchingType)
	model.RemoveMatchesFromDefaultStream = types.BoolValue(stream.RemoveMatchesFromDefaultStream)
	model.Enabled = types.BoolValue(!stream.Disabled)
	model.CreatorUserID = types.StringValue(stream.CreatorUserID)
	model.CreatedAt = types.StringValue(normalizeTimestamp(stream.CreatedAt))
	model.Default = types.BoolValue(stream.IsDefault)
	model.Editable = types.BoolValue(stream.IsEditable)
}

// UpgradeState migrates a 0.1.x (version 0) state: see state_upgrade.go.
func (r *streamResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: rawStateUpgrader(r, chain(
			convertAttribute("disabled", "enabled", invertBool),
			renameAttributes(map[string]string{"is_default": "default", "is_editable": "editable"}),
		)),
	}
}
