// stream_data_source.go - Terraform data source for Graylog streams
//
// A data source is read-only. Looked up by title (human-readable), unlike
// the resource, which is addressed by Graylog's opaque ID.
//
// Usage in .tf:
//
//	data "graylog_stream" "default" {
//	  title = "Default Stream"
//	}
//
//	# Then use: data.graylog_stream.default.id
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
	_ datasource.DataSource              = &streamDataSource{}
	_ datasource.DataSourceWithConfigure = &streamDataSource{}
)

// streamDataSource implements the graylog_stream data source
type streamDataSource struct {
	client *client.GraylogClient
}

// streamDataSourceModel maps the schema.
// title is the input (Required), everything else is output (Computed).
type streamDataSourceModel struct {
	ID                             types.String `tfsdk:"id"`
	Title                          types.String `tfsdk:"title"`
	Description                    types.String `tfsdk:"description"`
	IndexSetID                     types.String `tfsdk:"index_set_id"`
	MatchingType                   types.String `tfsdk:"matching_type"`
	RemoveMatchesFromDefaultStream types.Bool   `tfsdk:"remove_matches_from_default_stream"`
	Disabled                       types.Bool   `tfsdk:"disabled"`
	IsDefault                      types.Bool   `tfsdk:"is_default"`
}

func NewStreamDataSource() datasource.DataSource {
	return &streamDataSource{}
}

// Metadata sets the data source type name: "graylog_stream"
func (d *streamDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_stream"
}

// Schema defines the attributes.
// Only title is Required (the lookup key), the rest are Computed.
func (d *streamDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog stream, looked up by title",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the stream to look up",
				Required:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned stream ID",
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the stream",
				Computed:    true,
			},
			"index_set_id": schema.StringAttribute{
				Description: "ID of the index set this stream routes messages to",
				Computed:    true,
			},
			"matching_type": schema.StringAttribute{
				Description: "How stream rules combine ('AND' or 'OR')",
				Computed:    true,
			},
			"remove_matches_from_default_stream": schema.BoolAttribute{
				Description: "Whether messages matching this stream are removed from the default stream",
				Computed:    true,
			},
			"disabled": schema.BoolAttribute{
				Description: "Whether the stream is paused",
				Computed:    true,
			},
			"is_default": schema.BoolAttribute{
				Description: "Whether this is Graylog's built-in default stream",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *streamDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.GraylogClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.GraylogClient, got: %T", req.ProviderData),
		)
		return
	}

	d.client = c
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *streamDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config streamDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	stream, err := d.client.GetStreamByTitle(ctx, config.Title.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading stream",
			fmt.Sprintf("Could not read stream %q: %s", config.Title.ValueString(), err),
		)
		return
	}

	if stream == nil {
		resp.Diagnostics.AddError(
			"Stream not found",
			fmt.Sprintf("Stream %q does not exist in Graylog", config.Title.ValueString()),
		)
		return
	}

	config.ID = types.StringValue(stream.ID)
	config.Description = types.StringValue(stream.Description)
	config.IndexSetID = types.StringValue(stream.IndexSetID)
	config.MatchingType = types.StringValue(stream.MatchingType)
	config.RemoveMatchesFromDefaultStream = types.BoolValue(stream.RemoveMatchesFromDefaultStream)
	config.Disabled = types.BoolValue(stream.Disabled)
	config.IsDefault = types.BoolValue(stream.IsDefault)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
