// user_data_source.go - Terraform data source for Graylog users
//
// A data source is read-only: it fetches existing data without creating anything.
//
// Usage in .tf:
//
//	data "graylog_user" "admin" {
//	  username = "admin"
//	}
//
//	# Then use: data.graylog_user.admin.email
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
	_ datasource.DataSource              = &userDataSource{}
	_ datasource.DataSourceWithConfigure = &userDataSource{}
)

// userDataSource implements the graylog_user data source
type userDataSource struct {
	client *client.GraylogClient
}

// userDataSourceModel maps the schema.
// username is the input (Required), everything else is output (Computed).
type userDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	Username  types.String `tfsdk:"username"`
	Email     types.String `tfsdk:"email"`
	FirstName types.String `tfsdk:"first_name"`
	LastName  types.String `tfsdk:"last_name"`
	FullName  types.String `tfsdk:"full_name"`
	Roles     types.Set    `tfsdk:"roles"`
}

func NewUserDataSource() datasource.DataSource {
	return &userDataSource{}
}

// Metadata sets the data source type name: "graylog_user"
func (d *userDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

// Schema defines the attributes.
// Only username is Required (the lookup key), the rest are Computed (returned by the API).
func (d *userDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog user",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned user ID, e.g. for graylog_user_token's user_id",
				Computed:    true,
			},
			"username": schema.StringAttribute{
				Description: "Username to look up",
				Required:    true,
			},
			"email": schema.StringAttribute{
				Description: "Email address of the user",
				Computed:    true,
			},
			// Graylog returns first_name/last_name AND a computed full_name
			// (built server-side, can be the only one set on legacy accounts
			// such as the built-in "admin" user where first/last are null).
			"first_name": schema.StringAttribute{
				Description: "First name of the user",
				Computed:    true,
			},
			"last_name": schema.StringAttribute{
				Description: "Last name of the user",
				Computed:    true,
			},
			"full_name": schema.StringAttribute{
				Description: "Full display name of the user (computed by Graylog from first_name/last_name)",
				Computed:    true,
			},
			"roles": schema.SetAttribute{
				Description: "Set of role names assigned to the user",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *userDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	// 1. Read the input config (username)
	var config userDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Call the API
	user, err := d.client.GetUser(ctx, config.Username.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading user",
			fmt.Sprintf("Could not read user %s: %s", config.Username.ValueString(), err),
		)
		return
	}

	// 3. Check the user exists
	if user == nil {
		resp.Diagnostics.AddError(
			"User not found",
			fmt.Sprintf("User '%s' does not exist in Graylog", config.Username.ValueString()),
		)
		return
	}

	// 4. Map API response to Terraform state
	config.ID = types.StringValue(user.ID)
	config.Email = types.StringValue(user.Email)
	config.FirstName = types.StringValue(user.FirstName)
	config.LastName = types.StringValue(user.LastName)
	config.FullName = types.StringValue(user.FullName)

	rolesSet, diags := types.SetValueFrom(ctx, types.StringType, user.Roles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Roles = rolesSet

	// 5. Save state
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
