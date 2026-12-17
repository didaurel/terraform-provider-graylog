// pipeline_data_source.go - Terraform data source for Graylog pipelines
//
// Looked up by title OR id. Pipeline titles are enforced unique by a
// MongoDB index (see graylog_pipeline's own doc comment), but id is still
// offered as the unambiguous alternative, same as every other *ByTitle
// lookup in this provider.
//
// Usage in .tf:
//
//	data "graylog_pipeline" "example" {
//	  title = "my_pipeline"
//	}
//
//	# or: data "graylog_pipeline" "example" { id = "..." }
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
	_ datasource.DataSource                     = &pipelineDataSource{}
	_ datasource.DataSourceWithConfigure        = &pipelineDataSource{}
	_ datasource.DataSourceWithConfigValidators = &pipelineDataSource{}
)

type pipelineDataSource struct {
	client *client.GraylogClient
}

type pipelineDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
	Source      types.String `tfsdk:"source"`
	CreatedAt   types.String `tfsdk:"created_at"`
	ModifiedAt  types.String `tfsdk:"modified_at"`
}

func NewPipelineDataSource() datasource.DataSource {
	return &pipelineDataSource{}
}

func (d *pipelineDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline"
}

func (d *pipelineDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

func (d *pipelineDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog pipeline, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the pipeline to look up (derived by Graylog from its source — see graylog_pipeline). Use id if you ever have two pipelines sharing a title (shouldn't normally happen, MongoDB-enforced unique).",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned pipeline ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the pipeline. Null if not set.",
				Computed:    true,
			},
			"source": schema.StringAttribute{
				Description: "The pipeline's source in Graylog's pipeline DSL",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the pipeline was created at",
				Computed:    true,
			},
			"modified_at": schema.StringAttribute{
				Description: "Timestamp the pipeline was last modified at",
				Computed:    true,
			},
		},
	}
}

func (d *pipelineDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *pipelineDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config pipelineDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var pipeline *client.Pipeline
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		pipeline, err = d.client.GetPipeline(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		pipeline, err = d.client.GetPipelineByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading pipeline",
			fmt.Sprintf("Could not read pipeline with %s: %s", lookupDescription, err),
		)
		return
	}

	if pipeline == nil {
		resp.Diagnostics.AddError(
			"Pipeline not found",
			fmt.Sprintf("No pipeline with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(pipeline.ID)
	config.Title = types.StringValue(pipeline.Title)
	if pipeline.Description == nil {
		config.Description = types.StringNull()
	} else {
		config.Description = types.StringValue(*pipeline.Description)
	}
	config.Source = types.StringValue(pipeline.Source)
	config.CreatedAt = types.StringValue(normalizeTimestamp(pipeline.CreatedAt))
	config.ModifiedAt = types.StringValue(normalizeTimestamp(pipeline.ModifiedAt))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
