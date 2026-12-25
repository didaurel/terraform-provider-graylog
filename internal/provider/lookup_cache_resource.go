// lookup_cache_resource.go - Terraform resource for Graylog lookup table
// caches (see internal/client/lookup_caches.go's doc comment, and
// lookup_data_adapter_resource.go for the shared design reasoning: config
// shape varies by type, no secret-field metadata exists, PUT is a full
// replace).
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
	_ resource.Resource                 = &lookupCacheResource{}
	_ resource.ResourceWithConfigure    = &lookupCacheResource{}
	_ resource.ResourceWithImportState  = &lookupCacheResource{}
	_ resource.ResourceWithUpgradeState = &lookupCacheResource{}
)

// lookupCacheResource implements the graylog_lookup_cache resource
type lookupCacheResource struct {
	client *client.GraylogClient
}

// lookupCacheResourceModel maps the Terraform schema to Go types
type lookupCacheResourceModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Description   types.String         `tfsdk:"description"`
	Name          types.String         `tfsdk:"name"`
	ContentPack   types.String         `tfsdk:"content_pack"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
}

// NewLookupCacheResource is the constructor called by the provider
func NewLookupCacheResource() resource.Resource {
	return &lookupCacheResource{}
}

// Metadata sets the resource type name: "graylog_lookup_cache"
func (r *lookupCacheResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lookup_cache"
}

// Schema defines the resource's schema
func (r *lookupCacheResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 (0.2.0): attribute renames, see UpgradeState.
		Version:     1,
		Description: "Manages a Graylog lookup table cache (the caching side of a lookup table — see graylog_lookup_table). Graylog ships two types: \"guava_cache\" and \"none\" (no caching) — see GET /system/lookup/types/caches on your instance for each type's real field names and defaults.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned cache ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the cache",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the cache",
				Required:    true,
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the cache, referenced by graylog_lookup_table's cache_id (via this resource's id, not this name)",
				Required:    true,
			},
			"content_pack": schema.StringAttribute{
				Description: "ID of the content pack this cache was installed from, if any (always null for caches managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object (use jsonencode(...)), including \"type\" (\"guava_cache\" or \"none\"). guava_cache requires max_size, expire_after_access(_unit) and expire_after_write — other keys are optional with a Graylog-side default and don't need to be set (an omitted required key fails with a clear \"Missing required properties\" error at apply time). See GET /system/lookup/types/caches on your instance for real field names and defaults. Marked sensitive for consistency with graylog_lookup_data_adapter, even though neither built-in cache type carries credentials today.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
				Sensitive:   true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *lookupCacheResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new cache in Graylog
func (r *lookupCacheResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan lookupCacheResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cache, err := r.buildCache(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}

	created, err := r.client.CreateCache(ctx, cache)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating cache",
			fmt.Sprintf("Could not create cache %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	diags := r.mapCacheToState(created, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *lookupCacheResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state lookupCacheResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cache, err := r.client.GetCache(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cache",
			fmt.Sprintf("Could not read cache %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if cache == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := r.mapCacheToState(cache, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API. Full replace: config
// must include every required key for the cache's type on every update.
func (r *lookupCacheResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan lookupCacheResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state lookupCacheResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cache, err := r.buildCache(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	// Graylog's PUT requires the body's "id" to match the URL path
	// (confirmed via a real 400 "URL parameter ... does not match
	// parameter in request body" — same requirement as graylog_index_set).
	cache.ID = state.ID.ValueString()

	updated, err := r.client.UpdateCache(ctx, state.ID.ValueString(), cache)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cache",
			fmt.Sprintf("Could not update cache %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := r.mapCacheToState(updated, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the cache from Graylog. Fails with a clear Graylog error
// if a graylog_lookup_table still references it — Terraform's own
// dependency graph normally destroys the table first.
func (r *lookupCacheResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state lookupCacheResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteCache(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting cache",
			fmt.Sprintf("Could not delete cache %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_lookup_cache.example <id>`
func (r *lookupCacheResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// buildCache converts the plan into the API struct.
func (r *lookupCacheResource) buildCache(plan *lookupCacheResourceModel) (*client.Cache, error) {
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(plan.Configuration.ValueString()), &config); err != nil {
		return nil, fmt.Errorf("configuration must be a valid JSON object: %w", err)
	}

	return &client.Cache{
		Title:       plan.Title.ValueString(),
		Description: plan.Description.ValueString(),
		Name:        plan.Name.ValueString(),
		Config:      config,
	}, nil
}

// mapCacheToState maps API response fields to the Terraform state model.
// config is filtered down to the reference's own keys (see
// config_filter.go's top comment) — Graylog pads a minimal config with
// extra null-valued keys (confirmed empirically for guava_cache), which
// would otherwise show as a permanent diff against the user's own,
// intentionally minimal config.
func (r *lookupCacheResource) mapCacheToState(cache *client.Cache, model *lookupCacheResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	reference := model.Configuration // captured before being overwritten below

	model.ID = types.StringValue(cache.ID)
	model.Title = types.StringValue(cache.Title)
	model.Description = types.StringValue(cache.Description)
	model.Name = types.StringValue(cache.Name)

	if cache.ContentPack == nil {
		model.ContentPack = types.StringNull()
	} else {
		model.ContentPack = types.StringValue(*cache.ContentPack)
	}

	filtered := filterToReference(cache.Config, reference, func() (map[string]bool, bool) {
		return nonNullKeys(cache.Config), true
	})

	configJSON, err := json.Marshal(filtered)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}

// UpgradeState migrates a 0.1.x (version 0) state: see state_upgrade.go.
func (r *lookupCacheResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: rawStateUpgrader(r, renameAttributes(v0ConfigRename)),
	}
}
