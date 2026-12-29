// sidecar_collector_data_source.go - Terraform data source for Graylog
// sidecar collectors
//
// Mostly for the collectors Graylog ships, looked up by name and
// operating system (unique together), or by id:
//
//	data "graylog_sidecar_collector" "filebeat" {
//	  name                  = "filebeat"
//	  node_operating_system = "linux"
//	}
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ datasource.DataSource                     = &sidecarCollectorDataSource{}
	_ datasource.DataSourceWithConfigure        = &sidecarCollectorDataSource{}
	_ datasource.DataSourceWithConfigValidators = &sidecarCollectorDataSource{}
)

type sidecarCollectorDataSource struct {
	client *client.GraylogClient
}

func NewSidecarCollectorDataSource() datasource.DataSource {
	return &sidecarCollectorDataSource{}
}

func (d *sidecarCollectorDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sidecar_collector"
}

// ConfigValidators: either id, or name together with node_operating_system.
func (d *sidecarCollectorDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("name"), path.MatchRoot("id")),
		datasourcevalidator.RequiredTogether(path.MatchRoot("name"), path.MatchRoot("node_operating_system")),
	}
}

func (d *sidecarCollectorDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Description: description, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Fetches a Graylog sidecar collector, including the ones Graylog ships (filebeat, winlogbeat, nxlog...), by name and operating system, or by id",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Collector ID — the alternative to name + node_operating_system.",
				Optional:    true,
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Collector name, e.g. \"filebeat\". Requires node_operating_system: the same name exists once per operating system.",
				Optional:    true,
				Computed:    true,
			},
			"node_operating_system": schema.StringAttribute{
				Description: "Operating system of the collector to look up, with name: one of " + quotedList(sidecarOperatingSystems) + ".",
				Optional:    true,
				Computed:    true,
			},
			"service_type":          computed("How the sidecar runs the collector: `exec` or `svc` (Windows service)"),
			"executable_path":       computed("Path of the collector binary on the sidecar's host"),
			"execute_parameters":    computed("Command line parameters (%s is the rendered configuration file)"),
			"validation_parameters": computed("Command line parameters used to check a configuration"),
			"default_template":      computed("Configuration template new configurations start from"),
		},
	}
}

func (d *sidecarCollectorDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *sidecarCollectorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config sidecarCollectorModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var collector *client.SidecarCollector
	var err error
	var lookup string
	if !config.ID.IsNull() {
		lookup = fmt.Sprintf("id %q", config.ID.ValueString())
		collector, err = d.client.GetSidecarCollector(ctx, config.ID.ValueString())
	} else {
		lookup = fmt.Sprintf("name %q for %s", config.Name.ValueString(), config.NodeOperatingSystem.ValueString())
		collector, err = d.client.GetSidecarCollectorByNameAndOS(ctx, config.Name.ValueString(), config.NodeOperatingSystem.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar collector", fmt.Sprintf("Could not read sidecar collector with %s: %s", lookup, err))
		return
	}
	if collector == nil {
		resp.Diagnostics.AddError("Sidecar collector not found", fmt.Sprintf("No sidecar collector with %s exists in Graylog", lookup))
		return
	}
	mapSidecarCollectorToState(collector, &config)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
