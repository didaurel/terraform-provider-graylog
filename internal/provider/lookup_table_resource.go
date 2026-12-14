// lookup_table_resource.go - Terraform resource for Graylog lookup tables,
// tying a graylog_lookup_data_adapter and a graylog_lookup_cache together.
// See internal/client/lookup_tables.go.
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
	_ resource.Resource                = &lookupTableResource{}
	_ resource.ResourceWithConfigure   = &lookupTableResource{}
	_ resource.ResourceWithImportState = &lookupTableResource{}
)

// lookupTableResource implements the graylog_lookup_table resource
type lookupTableResource struct {
	client *client.GraylogClient
}

// lookupTableResourceModel maps the Terraform schema to Go types
type lookupTableResourceModel struct {
	ID                     types.String `tfsdk:"id"`
	Title                  types.String `tfsdk:"title"`
	Description            types.String `tfsdk:"description"`
	Name                   types.String `tfsdk:"name"`
	CacheID                types.String `tfsdk:"cache_id"`
	DataAdapterID          types.String `tfsdk:"data_adapter_id"`
	ContentPack            types.String `tfsdk:"content_pack"`
	DefaultSingleValue     types.String `tfsdk:"default_single_value"`
	DefaultSingleValueType types.String `tfsdk:"default_single_value_type"`
	DefaultMultiValue      types.String `tfsdk:"default_multi_value"`
	DefaultMultiValueType  types.String `tfsdk:"default_multi_value_type"`
}

// NewLookupTableResource is the constructor called by the provider
func NewLookupTableResource() resource.Resource {
	return &lookupTableResource{}
}

// Metadata sets the resource type name: "graylog_lookup_table"
func (r *lookupTableResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lookup_table"
}

// Schema defines the resource's schema
func (r *lookupTableResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog lookup table, referenced in pipeline rules via lookup()/lookup_value(). Ties a graylog_lookup_data_adapter and a graylog_lookup_cache together.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned lookup table ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the lookup table",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the lookup table",
				Required:    true,
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the lookup table, used to reference it in pipeline rules (e.g. lookup(\"this_name\", key))",
				Required:    true,
			},
			"cache_id": schema.StringAttribute{
				Description: "ID of the graylog_lookup_cache this table uses",
				Required:    true,
			},
			"data_adapter_id": schema.StringAttribute{
				Description: "ID of the graylog_lookup_data_adapter this table uses",
				Required:    true,
			},
			"content_pack": schema.StringAttribute{
				Description: "ID of the content pack this lookup table was installed from, if any (always null for lookup tables managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"default_single_value": schema.StringAttribute{
				Description: "Default single value returned when a lookup key isn't found. Ignored (but still required by Graylog) when default_single_value_type is \"NULL\".",
				Required:    true,
			},
			"default_single_value_type": schema.StringAttribute{
				Description: "Type of default_single_value (e.g. \"NULL\", \"STRING\", \"NUMBER\", \"BOOLEAN\") — not validated by this provider, Graylog rejects an invalid one itself",
				Required:    true,
			},
			"default_multi_value": schema.StringAttribute{
				Description: "Default multi value returned when a lookup key isn't found. Ignored (but still required by Graylog) when default_multi_value_type is \"NULL\".",
				Required:    true,
			},
			"default_multi_value_type": schema.StringAttribute{
				Description: "Type of default_multi_value (e.g. \"NULL\", \"OBJECT\") — not validated by this provider, Graylog rejects an invalid one itself",
				Required:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *lookupTableResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new lookup table in Graylog
func (r *lookupTableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan lookupTableResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	table := r.buildLookupTable(&plan)

	created, err := r.client.CreateLookupTable(ctx, table)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating lookup table",
			fmt.Sprintf("Could not create lookup table %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	r.mapLookupTableToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *lookupTableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state lookupTableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	table, err := r.client.GetLookupTable(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading lookup table",
			fmt.Sprintf("Could not read lookup table %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if table == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapLookupTableToState(table, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *lookupTableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan lookupTableResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state lookupTableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	table := r.buildLookupTable(&plan)
	// Graylog's PUT requires the body's "id" to match the URL path
	// (confirmed via a real 400 "URL parameter ... does not match
	// parameter in request body" — same requirement as
	// graylog_lookup_cache/graylog_lookup_data_adapter/graylog_index_set).
	table.ID = state.ID.ValueString()

	updated, err := r.client.UpdateLookupTable(ctx, state.ID.ValueString(), table)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating lookup table",
			fmt.Sprintf("Could not update lookup table %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	r.mapLookupTableToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the lookup table from Graylog
func (r *lookupTableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state lookupTableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteLookupTable(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting lookup table",
			fmt.Sprintf("Could not delete lookup table %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_lookup_table.example <id>`
func (r *lookupTableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// buildLookupTable converts the plan into the API struct.
func (r *lookupTableResource) buildLookupTable(plan *lookupTableResourceModel) *client.LookupTable {
	return &client.LookupTable{
		Title:                  plan.Title.ValueString(),
		Description:            plan.Description.ValueString(),
		Name:                   plan.Name.ValueString(),
		CacheID:                plan.CacheID.ValueString(),
		DataAdapterID:          plan.DataAdapterID.ValueString(),
		DefaultSingleValue:     plan.DefaultSingleValue.ValueString(),
		DefaultSingleValueType: plan.DefaultSingleValueType.ValueString(),
		DefaultMultiValue:      plan.DefaultMultiValue.ValueString(),
		DefaultMultiValueType:  plan.DefaultMultiValueType.ValueString(),
	}
}

// mapLookupTableToState maps API response fields to the Terraform state model.
func (r *lookupTableResource) mapLookupTableToState(table *client.LookupTable, model *lookupTableResourceModel) {
	model.ID = types.StringValue(table.ID)
	model.Title = types.StringValue(table.Title)
	model.Description = types.StringValue(table.Description)
	model.Name = types.StringValue(table.Name)
	model.CacheID = types.StringValue(table.CacheID)
	model.DataAdapterID = types.StringValue(table.DataAdapterID)
	if table.ContentPack == nil {
		model.ContentPack = types.StringNull()
	} else {
		model.ContentPack = types.StringValue(*table.ContentPack)
	}
	model.DefaultSingleValue = types.StringValue(table.DefaultSingleValue)
	model.DefaultSingleValueType = types.StringValue(table.DefaultSingleValueType)
	model.DefaultMultiValue = types.StringValue(table.DefaultMultiValue)
	model.DefaultMultiValueType = types.StringValue(table.DefaultMultiValueType)
}
