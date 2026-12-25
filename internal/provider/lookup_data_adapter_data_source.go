// lookup_data_adapter_data_source.go - Terraform data source for Graylog
// lookup table data adapters
//
// Looked up by title OR id — title alone is ambiguous, Graylog does not
// enforce data adapter titles to be unique.
//
// Usage in .tf:
//
//	data "graylog_lookup_data_adapter" "example" {
//	  title = "My adapter"
//	}
//
//	# or: data "graylog_lookup_data_adapter" "example" { id = "..." }
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ datasource.DataSource                     = &lookupDataAdapterDataSource{}
	_ datasource.DataSourceWithConfigure        = &lookupDataAdapterDataSource{}
	_ datasource.DataSourceWithConfigValidators = &lookupDataAdapterDataSource{}
)

type lookupDataAdapterDataSource struct {
	client *client.GraylogClient
}

type lookupDataAdapterDataSourceModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Description   types.String         `tfsdk:"description"`
	Name          types.String         `tfsdk:"name"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
}

func NewLookupDataAdapterDataSource() datasource.DataSource {
	return &lookupDataAdapterDataSource{}
}

func (d *lookupDataAdapterDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lookup_data_adapter"
}

func (d *lookupDataAdapterDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

func (d *lookupDataAdapterDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog lookup data adapter, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the data adapter to look up. Ambiguous if more than one data adapter shares this title — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned data adapter ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the data adapter",
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the data adapter, referenced by graylog_lookup_table's data_adapter_id (via this data source's id, not this name)",
				Computed:    true,
			},
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object. Marked sensitive, same reasoning as graylog_lookup_data_adapter's own configuration attribute — note this includes whatever secret_configuration set too (Graylog echoes it back in plain text, see that resource's doc comment).",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
				Sensitive:   true,
			},
		},
	}
}

func (d *lookupDataAdapterDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *lookupDataAdapterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config lookupDataAdapterDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var adapter *client.DataAdapter
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		adapter, err = d.client.GetDataAdapter(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		adapter, err = d.client.GetDataAdapterByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading data adapter",
			fmt.Sprintf("Could not read data adapter with %s: %s", lookupDescription, err),
		)
		return
	}

	if adapter == nil {
		resp.Diagnostics.AddError(
			"Data adapter not found",
			fmt.Sprintf("No data adapter with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(adapter.ID)
	config.Title = types.StringValue(adapter.Title)
	config.Description = types.StringValue(adapter.Description)
	config.Name = types.StringValue(adapter.Name)

	configJSON, err := json.Marshal(adapter.Config)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding configuration", err.Error())
		return
	}
	config.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
