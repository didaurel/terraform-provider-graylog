// stream_rule_data_source.go - Terraform data source for a single Graylog
// stream rule.
//
// Unlike most data sources here, there is no title/id ambiguity to resolve:
// a stream rule has no title at all (see graylog_stream_rule's schema —
// field/type/value/inverted/description), and GET /streams/{id}/rules/{id}
// is a direct, unambiguous lookup. So both stream_id and id are Required,
// not an Optional+Computed ExactlyOneOf pair.
//
// Usage in .tf:
//
//	data "graylog_stream_rule" "example" {
//	  stream_id = graylog_stream.example.id
//	  id        = "..."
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
	_ datasource.DataSource              = &streamRuleDataSource{}
	_ datasource.DataSourceWithConfigure = &streamRuleDataSource{}
)

// streamRuleDataSource implements the graylog_stream_rule data source
type streamRuleDataSource struct {
	client *client.GraylogClient
}

// streamRuleDataSourceModel maps the schema.
type streamRuleDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	StreamID    types.String `tfsdk:"stream_id"`
	Field       types.String `tfsdk:"field"`
	Type        types.Int64  `tfsdk:"type"`
	Value       types.String `tfsdk:"value"`
	Inverted    types.Bool   `tfsdk:"inverted"`
	Description types.String `tfsdk:"description"`
}

func NewStreamRuleDataSource() datasource.DataSource {
	return &streamRuleDataSource{}
}

// Metadata sets the data source type name: "graylog_stream_rule"
func (d *streamRuleDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_stream_rule"
}

// Schema defines the attributes. stream_id/id are both Required — a rule
// has no title to look it up by, so there's nothing to resolve from one
// alone the way the title/id data sources do.
func (d *streamRuleDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog stream rule, looked up by stream_id and id",
		Attributes: map[string]schema.Attribute{
			"stream_id": schema.StringAttribute{
				Description: "ID of the stream the rule belongs to (see graylog_stream)",
				Required:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned rule ID",
				Required:    true,
			},
			"field": schema.StringAttribute{
				Description: "Message field this rule matches against",
				Computed:    true,
			},
			"type": schema.Int64Attribute{
				Description: "Rule type: 1 = exact match, 2 = regex, 3 = greater than, 4 = smaller than, 5 = field presence, 6 = contains, 7 = always match, 8 = match input",
				Computed:    true,
			},
			"value": schema.StringAttribute{
				Description: "Value to match against",
				Computed:    true,
			},
			"inverted": schema.BoolAttribute{
				Description: "Whether the rule's match result is negated",
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the rule",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *streamRuleDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *streamRuleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config streamRuleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule, err := d.client.GetStreamRule(ctx, config.StreamID.ValueString(), config.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading stream rule",
			fmt.Sprintf("Could not read rule %s on stream %s: %s", config.ID.ValueString(), config.StreamID.ValueString(), err),
		)
		return
	}

	if rule == nil {
		resp.Diagnostics.AddError(
			"Stream rule not found",
			fmt.Sprintf("No rule %s exists on stream %s", config.ID.ValueString(), config.StreamID.ValueString()),
		)
		return
	}

	config.Field = types.StringValue(rule.Field)
	config.Type = types.Int64Value(rule.Type)
	config.Value = types.StringValue(rule.Value)
	config.Inverted = types.BoolValue(rule.Inverted)
	config.Description = types.StringValue(rule.Description)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
