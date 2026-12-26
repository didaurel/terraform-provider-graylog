// role_data_source.go - Terraform data source for Graylog roles
//
// A data source lets you READ existing data (read-only).
// Unlike a resource, it never creates/updates/deletes anything.
//
// Usage in .tf:
//
//	data "graylog_role" "admin" {
//	  name = "Admin"
//	}
//
//	# Then use: data.graylog_role.admin.permissions
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Ensures roleDataSource implements the required interfaces
var (
	_ datasource.DataSource              = &roleDataSource{}
	_ datasource.DataSourceWithConfigure = &roleDataSource{}
)

// roleDataSource implements the graylog_role data source
type roleDataSource struct {
	client *client.GraylogClient
}

// roleDataSourceModel is the data model for the data source
type roleDataSourceModel struct {
	// Name is the search criterion (input)
	Name types.String `tfsdk:"name"`
	// The following fields are outputs (Computed)
	ID          types.String `tfsdk:"id"`
	Description types.String `tfsdk:"description"`
	Permissions types.Set    `tfsdk:"permissions"`
	ReadOnly    types.Bool   `tfsdk:"read_only"`
}

// NewRoleDataSource creates a new instance of the data source
func NewRoleDataSource() datasource.DataSource {
	return &roleDataSource{}
}

// Metadata sets the data source's name
func (d *roleDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	// TypeName will be "graylog_role" (provider prefix + "_role")
	resp.TypeName = req.ProviderTypeName + "_role"
}

// Schema defines the data source's schema
func (d *roleDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Retrieves information about an existing Graylog role",
		Attributes: map[string]schema.Attribute{
			// Input: the name of the role to look up
			"name": schema.StringAttribute{
				Description: "Name of the role to look up",
				Required:    true,
			},
			// Outputs: values returned by the API
			"id": schema.StringAttribute{
				Description: "Graylog's ID for the role, what other objects reference (e.g. graylog_ldap_authentication_backend's default_roles)",
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the role",
				Computed:    true,
			},
			"permissions": schema.SetAttribute{
				Description: "Set of permissions held by the role",
				Computed:    true,
				ElementType: types.StringType,
			},
			"read_only": schema.BoolAttribute{
				Description: "Whether the role is read-only (built-in)",
				Computed:    true,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *roleDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read fetches the role data from the API
func (d *roleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	// 1. Read the configuration (the role name being looked up)
	var config roleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Call the API to fetch the role
	role, err := d.client.GetRole(ctx, config.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading role",
			fmt.Sprintf("Could not read role %s: %s", config.Name.ValueString(), err),
		)
		return
	}

	// 3. Check that the role exists
	if role == nil {
		resp.Diagnostics.AddError(
			"Role not found",
			fmt.Sprintf("Role '%s' does not exist in Graylog", config.Name.ValueString()),
		)
		return
	}

	// 4. Map the API data to the Terraform model. The ID only comes from
	// /authz/roles, not /roles/{name}.
	id, err := d.client.GetRoleID(ctx, config.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading role ID",
			fmt.Sprintf("Could not look up the ID of role %s: %s", config.Name.ValueString(), err),
		)
		return
	}
	if id == "" {
		resp.Diagnostics.AddError(
			"Error reading role ID",
			fmt.Sprintf("Role %s is not listed by /authz/roles", config.Name.ValueString()),
		)
		return
	}
	config.ID = types.StringValue(id)
	config.Description = types.StringValue(role.Description)
	config.ReadOnly = types.BoolValue(role.ReadOnly)

	// Convert permissions to types.Set
	permissionsSet, diags := types.SetValueFrom(ctx, types.StringType, role.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Permissions = permissionsSet

	// 5. Save the state
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
