// entity_share_data_source.go - Terraform data source for who a Graylog
// entity (stream, dashboard, event definition, output, ...) is shared
// with.
//
// Keyed by entity_grn, not id — same reasoning as graylog_entity_share
// itself (see its own doc comment and internal/client/entity_shares.go's
// package comment): Graylog's shares are a per-entity set of grants
// fetched via a "prepare" POST, not a resource with its own GET-by-id.
//
// Usage in .tf:
//
//	data "graylog_entity_share" "example" {
//	  entity_grn = "grn::::stream:${graylog_stream.example.id}"
//	}
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ datasource.DataSource              = &entityShareDataSource{}
	_ datasource.DataSourceWithConfigure = &entityShareDataSource{}
)

// entityShareDataSource implements the graylog_entity_share data source
type entityShareDataSource struct {
	client *client.GraylogClient
}

// entityShareDataSourceModel maps the schema.
type entityShareDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	EntityGRN           types.String `tfsdk:"entity_grn"`
	GranteeCapabilities types.Map    `tfsdk:"grantee_capabilities"`
}

func NewEntityShareDataSource() datasource.DataSource {
	return &entityShareDataSource{}
}

// Metadata sets the data source type name: "graylog_entity_share"
func (d *entityShareDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_entity_share"
}

// Schema defines the attributes. entity_grn is Required — it's the only
// real identifier for an entity's shares (see package doc comment).
func (d *entityShareDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches who an entity is shared with, looked up by entity_grn. Graylog does not validate that entity_grn refers to an entity that actually exists (confirmed empirically) — a nonexistent GRN reads back with an empty grantee_capabilities rather than an error.",
		Attributes: map[string]schema.Attribute{
			"entity_grn": schema.StringAttribute{
				Description: "GRN of the entity to look up, e.g. \"grn::::stream:${graylog_stream.example.id}\" (see graylog_entity_share's schema for the full format)",
				Required:    true,
			},
			"id": schema.StringAttribute{
				Description: "Mirrors entity_grn (informational only)",
				Computed:    true,
			},
			"grantee_capabilities": schema.MapAttribute{
				Description: "Map of grantee GRN to capability (\"view\", \"manage\", or \"own\")",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *entityShareDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *entityShareDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config entityShareDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, err := d.client.GetEntityShares(ctx, config.EntityGRN.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading entity shares",
			fmt.Sprintf("Could not read shares for %s: %s", config.EntityGRN.ValueString(), err),
		)
		return
	}

	config.ID = types.StringValue(state.Entity)
	granteeCapabilities, diags := types.MapValueFrom(ctx, types.StringType, state.GranteeCapabilities())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.GranteeCapabilities = granteeCapabilities

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
