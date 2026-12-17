// input_data_source.go - Terraform data source for Graylog inputs
//
// Looked up by title OR id — title alone is ambiguous, Graylog does not
// enforce input titles to be unique (same reasoning as
// graylog_stream/graylog_index_set's data sources).
//
// Usage in .tf:
//
//	data "graylog_input" "gelf" {
//	  title = "GELF HTTP"
//	}
//
//	# or: data "graylog_input" "gelf" { id = "..." }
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
	_ datasource.DataSource                     = &inputDataSource{}
	_ datasource.DataSourceWithConfigure        = &inputDataSource{}
	_ datasource.DataSourceWithConfigValidators = &inputDataSource{}
)

type inputDataSource struct {
	client *client.GraylogClient
}

// inputDataSourceModel maps the schema. title/id are both Optional+
// Computed (ExactlyOneOf, see ConfigValidators).
type inputDataSourceModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Type          types.String         `tfsdk:"type"`
	Global        types.Bool           `tfsdk:"global"`
	CreatorUserID types.String         `tfsdk:"creator_user_id"`
	CreatedAt     types.String         `tfsdk:"created_at"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
}

func NewInputDataSource() datasource.DataSource {
	return &inputDataSource{}
}

func (d *inputDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_input"
}

func (d *inputDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

func (d *inputDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog input, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the input to look up. Ambiguous if more than one input shares this title — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned input ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"type": schema.StringAttribute{
				Description: "Fully qualified Java class name of the input type",
				Computed:    true,
			},
			"global": schema.BoolAttribute{
				Description: "Whether the input runs cluster-wide",
				Computed:    true,
			},
			"creator_user_id": schema.StringAttribute{
				Description: "ID of the user that created the input",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the input was created at",
				Computed:    true,
			},
			// Encrypted keys come back as a {"is_set": true} placeholder,
			// never the real value (same confirmed behavior as
			// graylog_input's own Read) — marked sensitive defensively
			// anyway, same reasoning as graylog_output's configuration.
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object. Encrypted fields appear as {\"is_set\": true/false}, never their real value.",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
				Sensitive:   true,
			},
		},
	}
}

func (d *inputDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *inputDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config inputDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var input *client.Input
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		input, err = d.client.GetInput(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		input, err = d.client.GetInputByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading input",
			fmt.Sprintf("Could not read input with %s: %s", lookupDescription, err),
		)
		return
	}

	if input == nil {
		resp.Diagnostics.AddError(
			"Input not found",
			fmt.Sprintf("No input with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(input.ID)
	config.Title = types.StringValue(input.Title)
	config.Type = types.StringValue(input.Type)
	config.Global = types.BoolValue(input.Global)
	config.CreatorUserID = types.StringValue(input.CreatorUserID)
	config.CreatedAt = types.StringValue(normalizeTimestamp(input.CreatedAt))

	configJSON, err := json.Marshal(input.Attributes)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding configuration", err.Error())
		return
	}
	config.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
