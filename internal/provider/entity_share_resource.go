// entity_share_resource.go - Terraform resource for Graylog's
// entity-sharing system (see internal/client/entity_shares.go's doc
// comment for the full empirical basis). The modern equivalent of a
// since-unmaintained community provider's "share_entity" resource.
//
// Keyed by entity_grn, not an opaque server-assigned ID — same reasoning
// as graylog_pipeline_connection being keyed by stream_id: Graylog's
// shares are a per-entity set of grants, not a single object with its own
// ID. "id" is still present (Computed, mirroring entity_grn) for
// convention with every other resource here, but entity_grn is what's
// actually used for lookups, including import.
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ resource.Resource                = &entityShareResource{}
	_ resource.ResourceWithConfigure   = &entityShareResource{}
	_ resource.ResourceWithImportState = &entityShareResource{}
)

// entityShareResource implements the graylog_entity_share resource
type entityShareResource struct {
	client *client.GraylogClient
}

// entityShareResourceModel maps the Terraform schema to Go types
type entityShareResourceModel struct {
	ID                  types.String `tfsdk:"id"`
	EntityGRN           types.String `tfsdk:"entity_grn"`
	GranteeCapabilities types.Map    `tfsdk:"grantee_capabilities"`
}

// NewEntityShareResource is the constructor called by the provider
func NewEntityShareResource() resource.Resource {
	return &entityShareResource{}
}

// Metadata sets the resource type name: "graylog_entity_share"
func (r *entityShareResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_entity_share"
}

// Schema defines the resource's schema
func (r *entityShareResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages who an entity (stream, dashboard, event definition, output, ...) is shared with (/authz/shares). This is a full replace of the entity's grants every apply: a grantee not listed in grantee_capabilities is unshared, even if it was granted outside Terraform. Graylog does not validate that entity_grn refers to an entity that actually exists (confirmed empirically), so this resource also cannot detect the entity being deleted outside Terraform — destroy this resource explicitly rather than relying on that.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Mirrors entity_grn (informational only; not usable for lookups — use entity_grn for that, including for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"entity_grn": schema.StringAttribute{
				Description: "GRN of the entity to manage shares for, e.g. \"grn::::stream:${graylog_stream.example.id}\" (confirmed empirical format: \"grn::::<entity_type>:<entity_id>\", with two literal empty segments in the middle — not a typo). The entity_type varies by what's being shared (stream, dashboard, event_definition, output, ...) and is not validated by this provider.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// There's no way to "move" a share's grants to a
					// different entity — same reasoning as
					// graylog_pipeline_connection's stream_id.
					stringplanmodifier.RequiresReplace(),
				},
			},
			"grantee_capabilities": schema.MapAttribute{
				Description: "Map of grantee GRN to capability (\"view\", \"manage\", or \"own\"). Grantee GRN formats confirmed empirically: a user is \"grn::::user:<userId>\", the built-in \"everyone\" team is \"grn::::builtin-team:everyone\". Use {} to share with no one beyond the entity's owner.",
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(
						stringvalidator.OneOf("view", "manage", "own"),
					),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *entityShareResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create sets the entity's shares to exactly what's in the plan (full
// replace — there's nothing to "create" incrementally).
func (r *entityShareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan entityShareResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	granteeCapabilities, diags := extractStringMap(ctx, plan.GranteeCapabilities)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, err := r.client.UpdateEntityShares(ctx, plan.EntityGRN.ValueString(), granteeCapabilities)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating entity share",
			fmt.Sprintf("Could not share %s: %s", plan.EntityGRN.ValueString(), err),
		)
		return
	}

	mapDiags := mapEntityShareToState(ctx, state, &plan)
	resp.Diagnostics.Append(mapDiags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the entity's current shares via "prepare" (see
// internal/client/entity_shares.go's doc comment — there is no plain GET,
// and no way to detect the entity itself having been deleted).
func (r *entityShareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state entityShareResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	shareState, err := r.client.GetEntityShares(ctx, state.EntityGRN.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading entity share",
			fmt.Sprintf("Could not read shares for %s: %s", state.EntityGRN.ValueString(), err),
		)
		return
	}

	diags := mapEntityShareToState(ctx, shareState, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update replaces the entity's shares with the new plan (same call as
// Create — this API has no distinct "update" semantics beyond "replace").
func (r *entityShareResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan entityShareResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	granteeCapabilities, diags := extractStringMap(ctx, plan.GranteeCapabilities)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	shareState, err := r.client.UpdateEntityShares(ctx, plan.EntityGRN.ValueString(), granteeCapabilities)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating entity share",
			fmt.Sprintf("Could not update shares for %s: %s", plan.EntityGRN.ValueString(), err),
		)
		return
	}

	mapDiags := mapEntityShareToState(ctx, shareState, &plan)
	resp.Diagnostics.Append(mapDiags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete clears every share this resource manages (an empty
// selected_grantee_capabilities, confirmed empirically to remove existing
// grants rather than being a no-op — see the client package's doc
// comment) rather than leaving them in place, since the entity itself
// isn't necessarily being deleted too.
func (r *entityShareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state entityShareResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.UpdateEntityShares(ctx, state.EntityGRN.ValueString(), map[string]string{}); err != nil {
		resp.Diagnostics.AddError(
			"Error removing entity share",
			fmt.Sprintf("Could not remove shares for %s: %s", state.EntityGRN.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_entity_share.example <entity_grn>`
func (r *entityShareResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("entity_grn"), req, resp)
}

// mapEntityShareToState maps API response fields to the Terraform state model.
func mapEntityShareToState(ctx context.Context, state *client.EntityShareState, model *entityShareResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(state.Entity)
	model.EntityGRN = types.StringValue(state.Entity)

	granteeCapabilities, mapDiags := types.MapValueFrom(ctx, types.StringType, state.GranteeCapabilities())
	diags.Append(mapDiags...)
	model.GranteeCapabilities = granteeCapabilities

	return diags
}
