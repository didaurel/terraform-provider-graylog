// user_token_data_source.go - Terraform data source for a single Graylog
// user API token's metadata.
//
// Deliberately does NOT expose the token's secret value: Graylog only
// returns it once, in the generate response, and never again afterward
// (see internal/client/tokens.go's Token doc comment and
// graylog_user_token's own schema) — the list/get-by-id paths this data
// source uses never see it either, so there is nothing to leak here.
//
// Looked up by user_id (always required, since there's no endpoint to list
// tokens without it) plus name OR id — name alone can be ambiguous
// (Graylog does not enforce token name uniqueness, see GetTokenByName).
//
// Usage in .tf:
//
//	data "graylog_user_token" "example" {
//	  user_id = graylog_user.example.id
//	  name    = "cronjob"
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

// Compile-time interface checks
var (
	_ datasource.DataSource                     = &userTokenDataSource{}
	_ datasource.DataSourceWithConfigure        = &userTokenDataSource{}
	_ datasource.DataSourceWithConfigValidators = &userTokenDataSource{}
)

// userTokenDataSource implements the graylog_user_token data source
type userTokenDataSource struct {
	client *client.GraylogClient
}

// userTokenDataSourceModel maps the schema.
type userTokenDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	UserID     types.String `tfsdk:"user_id"`
	Name       types.String `tfsdk:"name"`
	LastAccess types.String `tfsdk:"last_access"`
	CreatedAt  types.String `tfsdk:"created_at"`
	ExpiresAt  types.String `tfsdk:"expires_at"`
}

func NewUserTokenDataSource() datasource.DataSource {
	return &userTokenDataSource{}
}

// Metadata sets the data source type name: "graylog_user_token"
func (d *userTokenDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_token"
}

// ConfigValidators requires exactly one of name/id — see package doc
// comment for why name alone can be ambiguous.
func (d *userTokenDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("name"),
			path.MatchRoot("id"),
		),
	}
}

// Schema defines the attributes. name/id are both Optional+Computed (see
// ConfigValidators); user_id is always Required.
func (d *userTokenDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches metadata about an existing Graylog user API token, looked up by user_id plus name or id. Does not expose the token's secret value — Graylog only returns it once, at creation, and never again afterward.",
		Attributes: map[string]schema.Attribute{
			"user_id": schema.StringAttribute{
				Description: "Server-assigned ID of the user the token belongs to (see graylog_user's 'id' attribute)",
				Required:    true,
			},
			"name": schema.StringAttribute{
				Description: "Name of the token to look up. Ambiguous if more than one of this user's tokens shares this name (Graylog doesn't enforce uniqueness) — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned token ID — the unambiguous alternative to name.",
				Optional:    true,
				Computed:    true,
			},
			"last_access": schema.StringAttribute{
				Description: "Timestamp of the last time the token was used",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the token was created at",
				Computed:    true,
			},
			"expires_at": schema.StringAttribute{
				Description: "Timestamp the token expires at",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *userTokenDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *userTokenDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config userTokenDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var token *client.Token
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		token, err = d.client.GetToken(ctx, config.UserID.ValueString(), config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("name %q", config.Name.ValueString())
		token, err = d.client.GetTokenByName(ctx, config.UserID.ValueString(), config.Name.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading user token",
			fmt.Sprintf("Could not read token with %s for user %s: %s", lookupDescription, config.UserID.ValueString(), err),
		)
		return
	}

	if token == nil {
		resp.Diagnostics.AddError(
			"User token not found",
			fmt.Sprintf("No token with %s exists for user %s in Graylog", lookupDescription, config.UserID.ValueString()),
		)
		return
	}

	config.ID = types.StringValue(token.ID)
	config.Name = types.StringValue(token.Name)
	config.LastAccess = types.StringValue(token.LastAccess)
	config.CreatedAt = types.StringValue(token.CreatedAt)
	config.ExpiresAt = types.StringValue(token.ExpiresAt)

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
