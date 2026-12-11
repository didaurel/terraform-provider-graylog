// index_set_data_source.go - Terraform data source for Graylog index sets
//
// A data source is read-only: it fetches existing data without creating
// anything. Looked up by title OR id — title alone is ambiguous, since
// Graylog does not enforce index set titles to be unique (see
// GetIndexSetByTitle's doc comment); id is the unambiguous alternative.
//
// Usage in .tf:
//
//	data "graylog_index_set" "default" {
//	  title = "Default index set"
//	}
//
//	# or: data "graylog_index_set" "default" { id = "..." }
//
//	# Then use: data.graylog_index_set.default.id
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
	_ datasource.DataSource                     = &indexSetDataSource{}
	_ datasource.DataSourceWithConfigure        = &indexSetDataSource{}
	_ datasource.DataSourceWithConfigValidators = &indexSetDataSource{}
)

// indexSetDataSource implements the graylog_index_set data source
type indexSetDataSource struct {
	client *client.GraylogClient
}

// indexSetDataSourceModel maps the schema.
// title and id are both Optional+Computed (ExactlyOneOf, see
// ConfigValidators): either one on its own is enough to find the index
// set, and whichever wasn't given is filled in from the result.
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

// ConfigValidators requires exactly one of title/id — looking up by title
// alone can be ambiguous (Graylog doesn't enforce uniqueness), so id is
// the unambiguous alternative rather than just a read-only output.
func (d *indexSetDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

// Schema defines the attributes. title/id are both Optional+Computed (see
// ConfigValidators for why), the rest are Computed-only outputs.
func (d *indexSetDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog index set, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the index set to look up. Ambiguous if more than one index set shares this title (Graylog doesn't enforce uniqueness) — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned index set ID — the unambiguous alternative to title.",
				Optional:    true,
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
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *indexSetDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config indexSetDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var indexSet *client.IndexSet
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		indexSet, err = d.client.GetIndexSet(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		indexSet, err = d.client.GetIndexSetByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading index set",
			fmt.Sprintf("Could not read index set with %s: %s", lookupDescription, err),
		)
		return
	}

	if indexSet == nil {
		resp.Diagnostics.AddError(
			"Index set not found",
			fmt.Sprintf("No index set with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(indexSet.ID)
	config.Title = types.StringValue(indexSet.Title)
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
