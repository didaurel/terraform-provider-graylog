// index_set_data_source.go - Terraform data source for Graylog index sets
//
// A data source is read-only: it fetches existing data without creating
// anything. Looked up by title (human-readable), unlike the resource,
// which is addressed by Graylog's opaque ID.
//
// Usage in .tf:
//
//	data "graylog_index_set" "default" {
//	  title = "Default index set"
//	}
//
//	# Then use: data.graylog_index_set.default.id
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
	_ datasource.DataSource              = &indexSetDataSource{}
	_ datasource.DataSourceWithConfigure = &indexSetDataSource{}
)

// indexSetDataSource implements the graylog_index_set data source
type indexSetDataSource struct {
	client *client.GraylogClient
}

// indexSetDataSourceModel maps the schema.
// title is the input (Required), everything else is output (Computed).
type indexSetDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	Title               types.String `tfsdk:"title"`
	Description         types.String `tfsdk:"description"`
	IndexPrefix         types.String `tfsdk:"index_prefix"`
	Shards              types.Int64  `tfsdk:"shards"`
	Replicas            types.Int64  `tfsdk:"replicas"`
	IndexAnalyzer       types.String `tfsdk:"index_analyzer"`
	RotationMinLifetime types.String `tfsdk:"rotation_min_lifetime"`
	RotationMaxLifetime types.String `tfsdk:"rotation_max_lifetime"`
	MaxNumberOfIndices  types.Int64  `tfsdk:"max_number_of_indices"`
	Default             types.Bool   `tfsdk:"default"`
	Writable            types.Bool   `tfsdk:"writable"`
}

func NewIndexSetDataSource() datasource.DataSource {
	return &indexSetDataSource{}
}

// Metadata sets the data source type name: "graylog_index_set"
func (d *indexSetDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_index_set"
}

// Schema defines the attributes.
// Only title is Required (the lookup key), the rest are Computed.
func (d *indexSetDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog index set, looked up by title",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the index set to look up",
				Required:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned index set ID",
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the index set",
				Computed:    true,
			},
			"index_prefix": schema.StringAttribute{
				Description: "Prefix for the underlying Elasticsearch/OpenSearch indices",
				Computed:    true,
			},
			"shards": schema.Int64Attribute{
				Description: "Number of shards per index",
				Computed:    true,
			},
			"replicas": schema.Int64Attribute{
				Description: "Number of replicas per index",
				Computed:    true,
			},
			"index_analyzer": schema.StringAttribute{
				Description: "Analyzer used for the indices",
				Computed:    true,
			},
			"rotation_min_lifetime": schema.StringAttribute{
				Description: "Minimum index lifetime before rotation is considered (ISO 8601 duration)",
				Computed:    true,
			},
			"rotation_max_lifetime": schema.StringAttribute{
				Description: "Maximum index lifetime before rotation is forced (ISO 8601 duration)",
				Computed:    true,
			},
			"max_number_of_indices": schema.Int64Attribute{
				Description: "Number of rotated indices kept before the oldest is deleted",
				Computed:    true,
			},
			"default": schema.BoolAttribute{
				Description: "Whether this is the cluster's default index set",
				Computed:    true,
			},
			"writable": schema.BoolAttribute{
				Description: "Whether the index set accepts writes",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *indexSetDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *indexSetDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config indexSetDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	indexSet, err := d.client.GetIndexSetByTitle(ctx, config.Title.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading index set",
			fmt.Sprintf("Could not read index set %q: %s", config.Title.ValueString(), err),
		)
		return
	}

	if indexSet == nil {
		resp.Diagnostics.AddError(
			"Index set not found",
			fmt.Sprintf("Index set %q does not exist in Graylog", config.Title.ValueString()),
		)
		return
	}

	config.ID = types.StringValue(indexSet.ID)
	config.Description = types.StringValue(indexSet.Description)
	config.IndexPrefix = types.StringValue(indexSet.IndexPrefix)
	config.Shards = types.Int64Value(indexSet.Shards)
	config.Replicas = types.Int64Value(indexSet.Replicas)
	config.IndexAnalyzer = types.StringValue(indexSet.IndexAnalyzer)
	config.RotationMinLifetime = types.StringValue(indexSet.RotationStrategy.IndexLifetimeMin)
	config.RotationMaxLifetime = types.StringValue(indexSet.RotationStrategy.IndexLifetimeMax)
	config.MaxNumberOfIndices = types.Int64Value(indexSet.RetentionStrategy.MaxNumberOfIndices)
	config.Default = types.BoolValue(indexSet.Default)
	config.Writable = types.BoolValue(indexSet.Writable)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
