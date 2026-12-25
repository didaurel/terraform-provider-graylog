// stream_data_source.go - Terraform data source for Graylog streams
//
// A data source is read-only. Looked up by title OR id — title alone is
// ambiguous, since Graylog does not enforce stream titles to be unique
// (see GetStreamByTitle's doc comment); id is the only way to look up a
// specific stream unambiguously when titles collide.
//
// Usage in .tf:
//
//	data "graylog_stream" "default" {
//	  title = "Default Stream"
//	}
//
//	# or: data "graylog_stream" "default" { id = "..." }
//
//	# Then use: data.graylog_stream.default.id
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

// Compile-time interface checks
var (
	_ datasource.DataSource                     = &streamDataSource{}
	_ datasource.DataSourceWithConfigure        = &streamDataSource{}
	_ datasource.DataSourceWithConfigValidators = &streamDataSource{}
)

// streamDataSource implements the graylog_stream data source
type streamDataSource struct {
	client *client.GraylogClient
}

// streamDataSourceModel maps the schema.
// title and id are both Optional+Computed (ExactlyOneOf, see
// ConfigValidators): either one on its own is enough to find the stream,
// and whichever wasn't given is filled in from the result.
type streamDataSourceModel struct {
	ID                             types.String `tfsdk:"id"`
	Title                          types.String `tfsdk:"title"`
	Description                    types.String `tfsdk:"description"`
	IndexSetID                     types.String `tfsdk:"index_set_id"`
	MatchingType                   types.String `tfsdk:"matching_type"`
	RemoveMatchesFromDefaultStream types.Bool   `tfsdk:"remove_matches_from_default_stream"`
	Enabled                        types.Bool   `tfsdk:"enabled"`
	Default                        types.Bool   `tfsdk:"default"`
}

func NewStreamDataSource() datasource.DataSource {
	return &streamDataSource{}
}

// Metadata sets the data source type name: "graylog_stream"
func (d *streamDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_stream"
}

// ConfigValidators requires exactly one of title/id — looking up by title
// alone can be ambiguous (Graylog doesn't enforce uniqueness), so id is
// the unambiguous alternative rather than just a read-only output.
func (d *streamDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

// Schema defines the attributes. title/id are both Optional+Computed (see
// ConfigValidators for why), the rest are Computed-only outputs.
func (d *streamDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog stream, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the stream to look up. Ambiguous if more than one stream shares this title (Graylog doesn't enforce uniqueness) — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned stream ID — the unambiguous alternative to title.",
				Optional:    true,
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
			"enabled": schema.BoolAttribute{
				Description: "Whether the stream is active (false when paused)",
				Computed:    true,
			},
			"default": schema.BoolAttribute{
				Description: "Whether this is Graylog's built-in default stream",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *streamDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *streamDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config streamDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var stream *client.Stream
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		stream, err = d.client.GetStream(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		stream, err = d.client.GetStreamByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading stream",
			fmt.Sprintf("Could not read stream with %s: %s", lookupDescription, err),
		)
		return
	}

	if stream == nil {
		resp.Diagnostics.AddError(
			"Stream not found",
			fmt.Sprintf("No stream with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(stream.ID)
	config.Title = types.StringValue(stream.Title)
	config.Description = types.StringValue(stream.Description)
	config.IndexSetID = types.StringValue(stream.IndexSetID)
	config.MatchingType = types.StringValue(stream.MatchingType)
	config.RemoveMatchesFromDefaultStream = types.BoolValue(stream.RemoveMatchesFromDefaultStream)
	config.Enabled = types.BoolValue(!stream.Disabled)
	config.Default = types.BoolValue(stream.IsDefault)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
