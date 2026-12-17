// pipeline_rule_data_source.go - Terraform data source for Graylog
// pipeline rules
//
// Looked up by title OR id. Pipeline rule titles are enforced unique by
// a MongoDB index (see graylog_pipeline_rule's own doc comment), but id
// is still offered as the unambiguous alternative, same as every other
// *ByTitle lookup in this provider.
//
// Usage in .tf:
//
//	data "graylog_pipeline_rule" "example" {
//	  title = "my_rule"
//	}
//
//	# or: data "graylog_pipeline_rule" "example" { id = "..." }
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
	_ datasource.DataSource                     = &pipelineRuleDataSource{}
	_ datasource.DataSourceWithConfigure        = &pipelineRuleDataSource{}
	_ datasource.DataSourceWithConfigValidators = &pipelineRuleDataSource{}
)

type pipelineRuleDataSource struct {
	client *client.GraylogClient
}

type pipelineRuleDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
	Source      types.String `tfsdk:"source"`
	CreatedAt   types.String `tfsdk:"created_at"`
	ModifiedAt  types.String `tfsdk:"modified_at"`
}

func NewPipelineRuleDataSource() datasource.DataSource {
	return &pipelineRuleDataSource{}
}

func (d *pipelineRuleDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_rule"
}

func (d *pipelineRuleDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

func (d *pipelineRuleDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog pipeline rule, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the pipeline rule to look up (derived by Graylog from its source — see graylog_pipeline_rule). Use id if you ever have two rules sharing a title (shouldn't normally happen, MongoDB-enforced unique).",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned pipeline rule ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the rule. Null if not set.",
				Computed:    true,
			},
			"source": schema.StringAttribute{
				Description: "The rule's source in the Graylog Pipeline Rule Language (GRL)",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the rule was created at",
				Computed:    true,
			},
			"modified_at": schema.StringAttribute{
				Description: "Timestamp the rule was last modified at",
				Computed:    true,
			},
		},
	}
}

func (d *pipelineRuleDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *pipelineRuleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config pipelineRuleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var rule *client.PipelineRule
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		rule, err = d.client.GetPipelineRule(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		rule, err = d.client.GetPipelineRuleByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading pipeline rule",
			fmt.Sprintf("Could not read pipeline rule with %s: %s", lookupDescription, err),
		)
		return
	}

	if rule == nil {
		resp.Diagnostics.AddError(
			"Pipeline rule not found",
			fmt.Sprintf("No pipeline rule with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(rule.ID)
	config.Title = types.StringValue(rule.Title)
	if rule.Description == nil {
		config.Description = types.StringNull()
	} else {
		config.Description = types.StringValue(*rule.Description)
	}
	config.Source = types.StringValue(rule.Source)
	config.CreatedAt = types.StringValue(normalizeTimestamp(rule.CreatedAt))
	config.ModifiedAt = types.StringValue(normalizeTimestamp(rule.ModifiedAt))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
