// index_set_template_data_source.go - Terraform data source for Graylog
// index set templates, looked up by title or id:
//
//	data "graylog_index_set_template" "custom" {
//	  title = "30 days"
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
	_ datasource.DataSource                     = &indexSetTemplateDataSource{}
	_ datasource.DataSourceWithConfigure        = &indexSetTemplateDataSource{}
	_ datasource.DataSourceWithConfigValidators = &indexSetTemplateDataSource{}
)

type indexSetTemplateDataSource struct {
	client *client.GraylogClient
}

type indexSetTemplateDataSourceModel struct {
	indexSetTemplateResourceModel
	BuiltIn types.Bool `tfsdk:"built_in"`
}

func NewIndexSetTemplateDataSource() datasource.DataSource {
	return &indexSetTemplateDataSource{}
}

func (d *indexSetTemplateDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_index_set_template"
}

func (d *indexSetTemplateDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("title"), path.MatchRoot("id")),
	}
}

func (d *indexSetTemplateDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches a Graylog index set template by title or id.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Template ID: the alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"title": schema.StringAttribute{
				Description: "Title of the template to look up, matched exactly among the templates Graylog lists (GET /system/indices/index_sets/templates/paginated). Graylog doesn't enforce unique titles: if several templates have it, the lookup fails, and id must be used instead.",
				Optional:    true,
				Computed:    true,
			},
			"description":    schema.StringAttribute{Description: "Description of the template", Computed: true},
			"shards":         schema.Int64Attribute{Description: "Number of shards per index", Computed: true},
			"replicas":       schema.Int64Attribute{Description: "Number of replicas per index", Computed: true},
			"index_analyzer": schema.StringAttribute{Description: "Analyzer used for the indices", Computed: true},
			"default":        schema.BoolAttribute{Description: "Whether this is the cluster's default template", Computed: true},
			"built_in":       schema.BoolAttribute{Description: "Whether Graylog ships this template (read-only in Graylog)", Computed: true},
		},
	}
	for name, a := range indexSetStrategyDataSourceAttributes() {
		resp.Schema.Attributes[name] = a
	}
}

func (d *indexSetTemplateDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *indexSetTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config indexSetTemplateDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var template *client.IndexSetTemplate
	var err error
	var lookup string
	if !config.ID.IsNull() {
		lookup = fmt.Sprintf("id %q", config.ID.ValueString())
		template, err = d.client.GetIndexSetTemplate(ctx, config.ID.ValueString())
	} else {
		lookup = fmt.Sprintf("title %q", config.Title.ValueString())
		template, err = d.client.GetIndexSetTemplateByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading index set template", fmt.Sprintf("Could not read index set template with %s: %s", lookup, err))
		return
	}
	if template == nil {
		resp.Diagnostics.AddError("Index set template not found", fmt.Sprintf("No index set template with %s exists in Graylog", lookup))
		return
	}
	mapIndexSetTemplateToState(template, &config.indexSetTemplateResourceModel)
	config.BuiltIn = types.BoolValue(template.BuiltIn)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
