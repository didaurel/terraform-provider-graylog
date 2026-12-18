// extractor_data_source.go - Terraform data source for a single Graylog
// input extractor.
//
// input_id is always Required (an extractor only exists in the context of
// an input, same as graylog_extractor itself); title OR id resolves the
// specific extractor — title alone can be ambiguous, since Graylog does
// not enforce extractor title uniqueness (see GetExtractorByTitle).
//
// Usage in .tf:
//
//	data "graylog_extractor" "example" {
//	  input_id = graylog_input.example.id
//	  title    = "Extract severity"
//	}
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

// Compile-time interface checks
var (
	_ datasource.DataSource                     = &extractorDataSource{}
	_ datasource.DataSourceWithConfigure        = &extractorDataSource{}
	_ datasource.DataSourceWithConfigValidators = &extractorDataSource{}
)

// extractorDataSource implements the graylog_extractor data source
type extractorDataSource struct {
	client *client.GraylogClient
}

// extractorDataSourceModel maps the schema.
type extractorDataSourceModel struct {
	ID              types.String         `tfsdk:"id"`
	InputID         types.String         `tfsdk:"input_id"`
	Title           types.String         `tfsdk:"title"`
	Type            types.String         `tfsdk:"type"`
	CursorStrategy  types.String         `tfsdk:"cursor_strategy"`
	SourceField     types.String         `tfsdk:"source_field"`
	TargetField     types.String         `tfsdk:"target_field"`
	ExtractorConfig jsontypes.Normalized `tfsdk:"extractor_config"`
	Converters      jsontypes.Normalized `tfsdk:"converters"`
	ConditionType   types.String         `tfsdk:"condition_type"`
	ConditionValue  types.String         `tfsdk:"condition_value"`
}

func NewExtractorDataSource() datasource.DataSource {
	return &extractorDataSource{}
}

// Metadata sets the data source type name: "graylog_extractor"
func (d *extractorDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extractor"
}

// ConfigValidators requires exactly one of title/id — see package doc
// comment for why title alone can be ambiguous.
func (d *extractorDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

// Schema defines the attributes. input_id is always Required; title/id
// are Optional+Computed (see ConfigValidators).
func (d *extractorDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog input extractor, looked up by input_id plus title or id",
		Attributes: map[string]schema.Attribute{
			"input_id": schema.StringAttribute{
				Description: "ID of the input the extractor belongs to (see graylog_input)",
				Required:    true,
			},
			"title": schema.StringAttribute{
				Description: "Title of the extractor to look up. Ambiguous if more than one extractor on this input shares this title (Graylog doesn't enforce uniqueness) — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned extractor ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"type": schema.StringAttribute{
				Description: "Extractor type (e.g. 'regex', 'grok', 'json', 'substring', 'copy_input')",
				Computed:    true,
			},
			"cursor_strategy": schema.StringAttribute{
				Description: "'copy' (extract into target_field) or 'cut' (move into target_field, removing it from source_field)",
				Computed:    true,
			},
			"source_field": schema.StringAttribute{
				Description: "Message field this extractor reads from",
				Computed:    true,
			},
			"target_field": schema.StringAttribute{
				Description: "Message field the extracted value is written to",
				Computed:    true,
			},
			"extractor_config": schema.StringAttribute{
				Description: "Extractor-type-specific configuration, as a JSON object",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
			},
			"converters": schema.StringAttribute{
				Description: "Converters applied to the extracted value, as a JSON array",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
			},
			"condition_type": schema.StringAttribute{
				Description: "'none', 'string', or 'regex' — whether this extractor only runs when a condition matches",
				Computed:    true,
			},
			"condition_value": schema.StringAttribute{
				Description: "Condition checked when condition_type is 'string' or 'regex'",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *extractorDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *extractorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config extractorDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	inputID := config.InputID.ValueString()
	var extractor *client.Extractor
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		extractor, err = d.client.GetExtractor(ctx, inputID, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		extractor, err = d.client.GetExtractorByTitle(ctx, inputID, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading extractor",
			fmt.Sprintf("Could not read extractor with %s on input %s: %s", lookupDescription, inputID, err),
		)
		return
	}

	if extractor == nil {
		resp.Diagnostics.AddError(
			"Extractor not found",
			fmt.Sprintf("No extractor with %s exists on input %s in Graylog", lookupDescription, inputID),
		)
		return
	}

	config.ID = types.StringValue(extractor.ID)
	config.Title = types.StringValue(extractor.Title)
	config.Type = types.StringValue(extractor.Type)
	config.CursorStrategy = types.StringValue(extractor.CursorStrategy)
	config.SourceField = types.StringValue(extractor.SourceField)
	config.TargetField = types.StringValue(extractor.TargetField)
	config.ConditionType = types.StringValue(extractor.ConditionType)
	config.ConditionValue = types.StringValue(extractor.ConditionValue)

	configJSON, err := json.Marshal(extractor.ExtractorConfig)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding extractor_config", err.Error())
		return
	}
	config.ExtractorConfig = jsontypes.NewNormalizedValue(string(configJSON))

	convertersJSON, err := json.Marshal(extractor.Converters)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding converters", err.Error())
		return
	}
	config.Converters = jsontypes.NewNormalizedValue(string(convertersJSON))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
