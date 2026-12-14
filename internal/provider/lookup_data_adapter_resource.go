// lookup_data_adapter_resource.go - Terraform resource for Graylog lookup
// table data adapters (see internal/client/lookup_data_adapters.go's doc
// comment for the full empirical basis).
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &lookupDataAdapterResource{}
	_ resource.ResourceWithConfigure   = &lookupDataAdapterResource{}
	_ resource.ResourceWithImportState = &lookupDataAdapterResource{}
)

// lookupDataAdapterResource implements the graylog_lookup_data_adapter resource
type lookupDataAdapterResource struct {
	client *client.GraylogClient
}

// lookupDataAdapterResourceModel maps the Terraform schema to Go types
type lookupDataAdapterResourceModel struct {
	ID                    types.String         `tfsdk:"id"`
	Title                 types.String         `tfsdk:"title"`
	Description           types.String         `tfsdk:"description"`
	Name                  types.String         `tfsdk:"name"`
	CustomErrorTTLEnabled types.Bool           `tfsdk:"custom_error_ttl_enabled"`
	CustomErrorTTL        types.Int64          `tfsdk:"custom_error_ttl"`
	CustomErrorTTLUnit    types.String         `tfsdk:"custom_error_ttl_unit"`
	ContentPack           types.String         `tfsdk:"content_pack"`
	Config                jsontypes.Normalized `tfsdk:"config"`
}

// NewLookupDataAdapterResource is the constructor called by the provider
func NewLookupDataAdapterResource() resource.Resource {
	return &lookupDataAdapterResource{}
}

// Metadata sets the resource type name: "graylog_lookup_data_adapter"
func (r *lookupDataAdapterResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lookup_data_adapter"
}

// Schema defines the resource's schema
func (r *lookupDataAdapterResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog lookup table data adapter (the data source side of a lookup table — see graylog_lookup_table)",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned data adapter ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the data adapter",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the data adapter",
				Required:    true,
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the data adapter, referenced by graylog_lookup_table's data_adapter_id (via this resource's id, not this name)",
				Required:    true,
			},
			"custom_error_ttl_enabled": schema.BoolAttribute{
				Description: "Whether to cache failed lookups for a custom duration (custom_error_ttl/custom_error_ttl_unit) instead of Graylog's default. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"custom_error_ttl": schema.Int64Attribute{
				Description: "Duration to cache failed lookups for, when custom_error_ttl_enabled is true (paired with custom_error_ttl_unit)",
				Optional:    true,
			},
			"custom_error_ttl_unit": schema.StringAttribute{
				Description: "Unit for custom_error_ttl (e.g. 'SECONDS', 'MINUTES')",
				Optional:    true,
			},
			// Always null for data adapters created through this API — only
			// set for ones installed via a Graylog content pack (same
			// reasoning as graylog_grok_pattern's content_pack).
			"content_pack": schema.StringAttribute{
				Description: "ID of the content pack this data adapter was installed from, if any (always null for data adapters managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// Config shape varies entirely by adapter type (csvfile,
			// httpjsonpath, dns, whois, ...) — see GET
			// /system/lookup/types/adapters for each type's default_config,
			// the authoritative source for real (snake_case) field names;
			// Graylog's own validation-error messages use misleading
			// camelCase. Sensitive since there's no reliable way to know
			// which fields, if any, are credentials for a given type
			// (unlike graylog_input, there's no is_encrypted-style
			// metadata here).
			"config": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object (use jsonencode(...)), including \"type\" (e.g. \"csvfile\"). Keys vary entirely by type, and some are required while others are optional with a Graylog-side default — an omitted required key fails with a clear \"Missing required properties\" error at apply time. See GET /system/lookup/types/adapters on your instance for each type's real field names and defaults. Marked sensitive since some types' config carries credentials with no reliable way to tell which.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
				Sensitive:   true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *lookupDataAdapterResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new data adapter in Graylog
func (r *lookupDataAdapterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	adapter, err := r.buildDataAdapter(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid config", err.Error())
		return
	}

	created, err := r.client.CreateDataAdapter(ctx, adapter)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating data adapter",
			fmt.Sprintf("Could not create data adapter %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	diags := r.mapDataAdapterToState(created, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *lookupDataAdapterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	adapter, err := r.client.GetDataAdapter(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading data adapter",
			fmt.Sprintf("Could not read data adapter %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if adapter == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := r.mapDataAdapterToState(adapter, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API. Full replace: config
// must include every required key for the adapter's type on every update.
func (r *lookupDataAdapterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	adapter, err := r.buildDataAdapter(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid config", err.Error())
		return
	}
	// Graylog's PUT requires the body's "id" to match the URL path
	// (confirmed via a real 400 "URL parameter ... does not match
	// parameter in request body" — same requirement as graylog_index_set).
	adapter.ID = state.ID.ValueString()

	updated, err := r.client.UpdateDataAdapter(ctx, state.ID.ValueString(), adapter)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating data adapter",
			fmt.Sprintf("Could not update data adapter %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := r.mapDataAdapterToState(updated, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the data adapter from Graylog. Fails with a clear
// Graylog error if a graylog_lookup_table still references it — Terraform's
// own dependency graph normally destroys the table first.
func (r *lookupDataAdapterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteDataAdapter(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting data adapter",
			fmt.Sprintf("Could not delete data adapter %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_lookup_data_adapter.example <id>`
func (r *lookupDataAdapterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// buildDataAdapter converts the plan into the API struct.
func (r *lookupDataAdapterResource) buildDataAdapter(plan *lookupDataAdapterResourceModel) (*client.DataAdapter, error) {
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(plan.Config.ValueString()), &config); err != nil {
		return nil, fmt.Errorf("config must be a valid JSON object: %w", err)
	}

	adapter := &client.DataAdapter{
		Title:                 plan.Title.ValueString(),
		Description:           plan.Description.ValueString(),
		Name:                  plan.Name.ValueString(),
		CustomErrorTTLEnabled: plan.CustomErrorTTLEnabled.ValueBool(),
		Config:                config,
	}
	if !plan.CustomErrorTTL.IsNull() {
		v := plan.CustomErrorTTL.ValueInt64()
		adapter.CustomErrorTTL = &v
	}
	if !plan.CustomErrorTTLUnit.IsNull() {
		v := plan.CustomErrorTTLUnit.ValueString()
		adapter.CustomErrorTTLUnit = &v
	}
	return adapter, nil
}

// mapDataAdapterToState maps API response fields to the Terraform state model.
// config is filtered down to the reference's own keys (see
// config_filter.go's top comment) — a precaution for adapter types that
// pad the way guava_cache was confirmed to (only csvfile has actually been
// tested, and it did NOT get extra keys back, but there are ~10 other
// types this provider has never exercised).
func (r *lookupDataAdapterResource) mapDataAdapterToState(adapter *client.DataAdapter, model *lookupDataAdapterResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	reference := model.Config // captured before being overwritten below

	model.ID = types.StringValue(adapter.ID)
	model.Title = types.StringValue(adapter.Title)
	model.Description = types.StringValue(adapter.Description)
	model.Name = types.StringValue(adapter.Name)
	model.CustomErrorTTLEnabled = types.BoolValue(adapter.CustomErrorTTLEnabled)

	if adapter.CustomErrorTTL == nil {
		model.CustomErrorTTL = types.Int64Null()
	} else {
		model.CustomErrorTTL = types.Int64Value(*adapter.CustomErrorTTL)
	}
	if adapter.CustomErrorTTLUnit == nil {
		model.CustomErrorTTLUnit = types.StringNull()
	} else {
		model.CustomErrorTTLUnit = types.StringValue(*adapter.CustomErrorTTLUnit)
	}
	if adapter.ContentPack == nil {
		model.ContentPack = types.StringNull()
	} else {
		model.ContentPack = types.StringValue(*adapter.ContentPack)
	}

	filtered := filterToReference(adapter.Config, reference, func() (map[string]bool, bool) {
		return nonNullKeys(adapter.Config), true
	})

	configJSON, err := json.Marshal(filtered)
	if err != nil {
		diags.AddError("Error encoding config", err.Error())
		return diags
	}
	model.Config = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}
