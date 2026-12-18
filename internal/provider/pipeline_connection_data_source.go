// pipeline_connection_data_source.go - Terraform data source for which
// pipelines are connected to a stream.
//
// Keyed by stream_id, not id — same reasoning as graylog_pipeline_connection
// itself (see its own doc comment): Graylog stores one connection document
// per stream, and there is no per-stream GET keyed by the document's own
// "id" (confirmed empirically, see GetPipelineConnection).
//
// Usage in .tf:
//
//	data "graylog_pipeline_connection" "example" {
//	  stream_id = graylog_stream.example.id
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
	_ datasource.DataSource              = &pipelineConnectionDataSource{}
	_ datasource.DataSourceWithConfigure = &pipelineConnectionDataSource{}
)

// pipelineConnectionDataSource implements the graylog_pipeline_connection data source
type pipelineConnectionDataSource struct {
	client *client.GraylogClient
}

// pipelineConnectionDataSourceModel maps the schema.
type pipelineConnectionDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	StreamID    types.String `tfsdk:"stream_id"`
	PipelineIDs types.Set    `tfsdk:"pipeline_ids"`
}

func NewPipelineConnectionDataSource() datasource.DataSource {
	return &pipelineConnectionDataSource{}
}

// Metadata sets the data source type name: "graylog_pipeline_connection"
func (d *pipelineConnectionDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_connection"
}

// Schema defines the attributes. stream_id is Required — it's the only
// real identifier for a connection document (see package doc comment).
func (d *pipelineConnectionDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches which pipelines are connected to a stream, looked up by stream_id",
		Attributes: map[string]schema.Attribute{
			"stream_id": schema.StringAttribute{
				Description: "ID of the stream to look up (see graylog_stream)",
				Required:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned ID of the underlying connection document (informational only; not usable for lookups)",
				Computed:    true,
			},
			"pipeline_ids": schema.SetAttribute{
				Description: "IDs of the pipelines connected to this stream (see graylog_pipeline)",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *pipelineConnectionDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *pipelineConnectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config pipelineConnectionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	connection, err := d.client.GetPipelineConnection(ctx, config.StreamID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading pipeline connection",
			fmt.Sprintf("Could not read pipeline connection for stream %s: %s", config.StreamID.ValueString(), err),
		)
		return
	}

	if connection == nil {
		resp.Diagnostics.AddError(
			"Pipeline connection not found",
			fmt.Sprintf("No pipeline connection document exists for stream %s", config.StreamID.ValueString()),
		)
		return
	}

	config.ID = types.StringValue(connection.ID)
	pipelineIDs, diags := types.SetValueFrom(ctx, types.StringType, connection.PipelineIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.PipelineIDs = pipelineIDs

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
