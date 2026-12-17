// lookup_table_data_source.go - Terraform data source for Graylog lookup
// tables
//
// Looked up by title OR id — title alone is ambiguous, Graylog does not
// enforce lookup table titles to be unique.
//
// Usage in .tf:
//
//	data "graylog_lookup_table" "example" {
//	  title = "My lookup table"
//	}
//
//	# or: data "graylog_lookup_table" "example" { id = "..." }
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ datasource.DataSource                     = &lookupTableDataSource{}
	_ datasource.DataSourceWithConfigure        = &lookupTableDataSource{}
	_ datasource.DataSourceWithConfigValidators = &lookupTableDataSource{}
)

type lookupTableDataSource struct {
	client *client.GraylogClient
}

type lookupTableDataSourceModel struct {
	ID            types.String `tfsdk:"id"`
	Title         types.String `tfsdk:"title"`
	Description   types.String `tfsdk:"description"`
	Name          types.String `tfsdk:"name"`
	CacheID       types.String `tfsdk:"cache_id"`
	DataAdapterID types.String `tfsdk:"data_adapter_id"`
}

func NewLookupTableDataSource() datasource.DataSource {
	return &lookupTableDataSource{}
}

func (d *lookupTableDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lookup_table"
}

func (d *lookupTableDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

func (d *lookupTableDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog lookup table, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the lookup table to look up. Ambiguous if more than one lookup table shares this title — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned lookup table ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the lookup table",
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the lookup table, used to reference it from pipeline rules",
				Computed:    true,
			},
			"cache_id": schema.StringAttribute{
				Description: "ID of the graylog_lookup_cache this table uses",
				Computed:    true,
			},
			"data_adapter_id": schema.StringAttribute{
				Description: "ID of the graylog_lookup_data_adapter this table uses",
				Computed:    true,
			},
		},
	}
}

func (d *lookupTableDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *lookupTableDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config lookupTableDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var table *client.LookupTable
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		table, err = d.client.GetLookupTable(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		table, err = d.client.GetLookupTableByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading lookup table",
			fmt.Sprintf("Could not read lookup table with %s: %s", lookupDescription, err),
		)
		return
	}

	if table == nil {
		resp.Diagnostics.AddError(
			"Lookup table not found",
			fmt.Sprintf("No lookup table with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(table.ID)
	config.Title = types.StringValue(table.Title)
	config.Description = types.StringValue(table.Description)
	config.Name = types.StringValue(table.Name)
	config.CacheID = types.StringValue(table.CacheID)
	config.DataAdapterID = types.StringValue(table.DataAdapterID)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
