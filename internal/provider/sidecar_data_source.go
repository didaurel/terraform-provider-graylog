// sidecar_data_source.go - Terraform data source for a registered Graylog
// sidecar, looked up by node name (usually the host name) or node ID:
//
//	data "graylog_sidecar" "web1" {
//	  node_name = "web-1"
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
	_ datasource.DataSource                     = &sidecarDataSource{}
	_ datasource.DataSourceWithConfigure        = &sidecarDataSource{}
	_ datasource.DataSourceWithConfigValidators = &sidecarDataSource{}
)

type sidecarDataSource struct {
	client *client.GraylogClient
}

type sidecarDataSourceModel struct {
	NodeID          types.String `tfsdk:"node_id"`
	NodeName        types.String `tfsdk:"node_name"`
	OperatingSystem types.String `tfsdk:"operating_system"`
	Tags            types.Set    `tfsdk:"tags"`
	Active          types.Bool   `tfsdk:"active"`
	LastSeen        types.String `tfsdk:"last_seen"`
	SidecarVersion  types.String `tfsdk:"sidecar_version"`
}

func NewSidecarDataSource() datasource.DataSource {
	return &sidecarDataSource{}
}

func (d *sidecarDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sidecar"
}

func (d *sidecarDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("node_name"), path.MatchRoot("node_id")),
	}
}

func (d *sidecarDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Description: description, Computed: true}
	}
	resp.Schema = schema.Schema{
		Description: "Fetches a sidecar registered with Graylog, by node name or node ID.",
		Attributes: map[string]schema.Attribute{
			"node_id": schema.StringAttribute{
				Description: "The sidecar's node ID: the alternative to node_name.",
				Optional:    true,
				Computed:    true,
			},
			"node_name": schema.StringAttribute{
				Description: "The sidecar's node name, usually its host name, matched exactly. If several sidecars have it, the lookup fails, and node_id must be used instead.",
				Optional:    true,
				Computed:    true,
			},
			"operating_system": computed("Operating system the sidecar reports"),
			"tags": schema.SetAttribute{
				Description: "Tags the sidecar reports; configurations with a matching tag are assigned to it",
				ElementType: types.StringType,
				Computed:    true,
			},
			"active":          schema.BoolAttribute{Description: "Whether the sidecar checked in recently", Computed: true},
			"last_seen":       computed("When the sidecar last checked in"),
			"sidecar_version": computed("Version of the sidecar"),
		},
	}
}

func (d *sidecarDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *sidecarDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config sidecarDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var sidecar *client.Sidecar
	var err error
	var lookup string
	if !config.NodeID.IsNull() {
		lookup = fmt.Sprintf("node ID %q", config.NodeID.ValueString())
		sidecar, err = d.client.GetSidecar(ctx, config.NodeID.ValueString())
	} else {
		lookup = fmt.Sprintf("node name %q", config.NodeName.ValueString())
		sidecar, err = d.client.GetSidecarByName(ctx, config.NodeName.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar", fmt.Sprintf("Could not read sidecar with %s: %s", lookup, err))
		return
	}
	if sidecar == nil {
		resp.Diagnostics.AddError("Sidecar not found", fmt.Sprintf("No sidecar with %s has registered with Graylog", lookup))
		return
	}
	config.NodeID = types.StringValue(sidecar.NodeID)
	config.NodeName = types.StringValue(sidecar.NodeName)
	config.OperatingSystem = types.StringValue(sidecar.NodeDetails.OperatingSystem)
	tags := sidecar.NodeDetails.Tags
	if tags == nil {
		tags = []string{}
	}
	tagSet, diags := types.SetValueFrom(ctx, types.StringType, tags)
	resp.Diagnostics.Append(diags...)
	config.Tags = tagSet
	config.Active = types.BoolValue(sidecar.Active)
	config.LastSeen = types.StringValue("")
	if sidecar.LastSeen != nil {
		config.LastSeen = types.StringValue(fmt.Sprint(sidecar.LastSeen))
	}
	config.SidecarVersion = types.StringValue(sidecar.SidecarVersion)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
