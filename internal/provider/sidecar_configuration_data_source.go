// sidecar_configuration_data_source.go - Terraform data source for Graylog
// sidecar configurations, looked up by name or id:
//
//	data "graylog_sidecar_configuration" "filebeat" {
//	  name = "filebeat-linux"
//	}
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
	_ datasource.DataSource                     = &sidecarConfigurationDataSource{}
	_ datasource.DataSourceWithConfigure        = &sidecarConfigurationDataSource{}
	_ datasource.DataSourceWithConfigValidators = &sidecarConfigurationDataSource{}
)

type sidecarConfigurationDataSource struct {
	client *client.GraylogClient
}

func NewSidecarConfigurationDataSource() datasource.DataSource {
	return &sidecarConfigurationDataSource{}
}

func (d *sidecarConfigurationDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sidecar_configuration"
}

func (d *sidecarConfigurationDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("name"), path.MatchRoot("id")),
	}
}

func (d *sidecarConfigurationDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Description: description, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Fetches a Graylog sidecar configuration by name or id.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Configuration ID: the alternative to name.",
				Optional:    true,
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Name of the configuration to look up, matched exactly (Graylog refuses duplicate names).",
				Optional:    true,
				Computed:    true,
			},
			"collector_id": computed("ID of the collector the configuration is for"),
			"color":        computed("Color the web interface shows the configuration with"),
			"template":     computed("The collector's configuration file template"),
			"tags": schema.SetAttribute{
				Description: "Sidecars whose tags match get the configuration assigned",
				ElementType: types.StringType,
				Computed:    true,
			},
		},
	}
}

func (d *sidecarConfigurationDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *sidecarConfigurationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config sidecarConfigurationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	lookup := fmt.Sprintf("id %q", id)
	if config.ID.IsNull() {
		lookup = fmt.Sprintf("name %q", config.Name.ValueString())
		var err error
		id, err = d.client.GetSidecarConfigurationIDByName(ctx, config.Name.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error reading sidecar configuration", fmt.Sprintf("Could not look up sidecar configuration with %s: %s", lookup, err))
			return
		}
	}
	// The list leaves out the template: read the configuration itself.
	var configuration *client.SidecarConfiguration
	if id != "" {
		var err error
		configuration, err = d.client.GetSidecarConfiguration(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Error reading sidecar configuration", fmt.Sprintf("Could not read sidecar configuration with %s: %s", lookup, err))
			return
		}
	}
	if configuration == nil {
		resp.Diagnostics.AddError("Sidecar configuration not found", fmt.Sprintf("No sidecar configuration with %s exists in Graylog", lookup))
		return
	}
	mapSidecarConfigurationToState(configuration, &config)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
