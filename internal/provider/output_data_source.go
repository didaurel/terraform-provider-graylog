// output_data_source.go - Terraform data source for Graylog outputs
//
// Looked up by title OR id — title alone is ambiguous, Graylog does not
// enforce output titles to be unique.
//
// Usage in .tf:
//
//	data "graylog_output" "relay" {
//	  title = "Syslog relay"
//	}
//
//	# or: data "graylog_output" "relay" { id = "..." }
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ datasource.DataSource                     = &outputDataSource{}
	_ datasource.DataSourceWithConfigure        = &outputDataSource{}
	_ datasource.DataSourceWithConfigValidators = &outputDataSource{}
)

type outputDataSource struct {
	client *client.GraylogClient
}

type outputDataSourceModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Type          types.String         `tfsdk:"type"`
	CreatorUserID types.String         `tfsdk:"creator_user_id"`
	CreatedAt     types.String         `tfsdk:"created_at"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
}

func NewOutputDataSource() datasource.DataSource {
	return &outputDataSource{}
}

func (d *outputDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_output"
}

func (d *outputDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

func (d *outputDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog output, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the output to look up. Ambiguous if more than one output shares this title — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned output ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"type": schema.StringAttribute{
				Description: "Fully qualified Java class name of the output type",
				Computed:    true,
			},
			"creator_user_id": schema.StringAttribute{
				Description: "ID of the user that created the output",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the output was created at",
				Computed:    true,
			},
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object. Graylog does not validate or mask this at all (see graylog_output's own doc comment) — marked sensitive since some types' config carries credentials.",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
				Sensitive:   true,
			},
		},
	}
}

func (d *outputDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *outputDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config outputDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var output *client.Output
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		output, err = d.client.GetOutput(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		output, err = d.client.GetOutputByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading output",
			fmt.Sprintf("Could not read output with %s: %s", lookupDescription, err),
		)
		return
	}

	if output == nil {
		resp.Diagnostics.AddError(
			"Output not found",
			fmt.Sprintf("No output with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(output.ID)
	config.Title = types.StringValue(output.Title)
	config.Type = types.StringValue(output.Type)
	config.CreatorUserID = types.StringValue(output.CreatorUserID)
	config.CreatedAt = types.StringValue(normalizeTimestamp(output.CreatedAt))

	configJSON, err := json.Marshal(output.Configuration)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding configuration", err.Error())
		return
	}
	config.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
