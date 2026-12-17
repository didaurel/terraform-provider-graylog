// grok_pattern_data_source.go - Terraform data source for Graylog grok
// patterns
//
// Looked up by name OR id (grok patterns are keyed by name, not title —
// see graylog_grok_pattern). Name alone is ambiguous if, for some reason,
// two patterns share one (not independently re-verified for this
// resource specifically, same reasoning as GetGrokPatternByName's doc
// comment).
//
// Usage in .tf:
//
//	data "graylog_grok_pattern" "example" {
//	  name = "MY_PATTERN"
//	}
//
//	# or: data "graylog_grok_pattern" "example" { id = "..." }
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
	_ datasource.DataSource                     = &grokPatternDataSource{}
	_ datasource.DataSourceWithConfigure        = &grokPatternDataSource{}
	_ datasource.DataSourceWithConfigValidators = &grokPatternDataSource{}
)

type grokPatternDataSource struct {
	client *client.GraylogClient
}

type grokPatternDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Pattern types.String `tfsdk:"pattern"`
}

func NewGrokPatternDataSource() datasource.DataSource {
	return &grokPatternDataSource{}
}

func (d *grokPatternDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_grok_pattern"
}

func (d *grokPatternDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("name"),
			path.MatchRoot("id"),
		),
	}
}

func (d *grokPatternDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog grok pattern (including Graylog's own built-in ones, e.g. MINUTE/BASE10NUM), looked up by name or id",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Name of the grok pattern to look up. Use id instead if more than one pattern ever shares a name.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned grok pattern ID — the unambiguous alternative to name.",
				Optional:    true,
				Computed:    true,
			},
			"pattern": schema.StringAttribute{
				Description: "The grok pattern's regular expression",
				Computed:    true,
			},
		},
	}
}

func (d *grokPatternDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *grokPatternDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config grokPatternDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var pattern *client.GrokPattern
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		pattern, err = d.client.GetGrokPattern(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("name %q", config.Name.ValueString())
		pattern, err = d.client.GetGrokPatternByName(ctx, config.Name.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading grok pattern",
			fmt.Sprintf("Could not read grok pattern with %s: %s", lookupDescription, err),
		)
		return
	}

	if pattern == nil {
		resp.Diagnostics.AddError(
			"Grok pattern not found",
			fmt.Sprintf("No grok pattern with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(pattern.ID)
	config.Name = types.StringValue(pattern.Name)
	config.Pattern = types.StringValue(pattern.Pattern)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
