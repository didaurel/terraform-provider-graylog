// ldap_authentication_backend_data_source.go - Terraform data source for
// a single Graylog LDAP authentication service backend.
//
// Looked up by title OR id — title alone can be ambiguous, since Graylog
// does not enforce backend title uniqueness (see
// GetAuthenticationBackendByTitle). Never exposes a bind password — only
// system_user_password_set, the same is_set-derived informational flag
// graylog_ldap_authentication_backend itself exposes.
//
// Usage in .tf:
//
//	data "graylog_ldap_authentication_backend" "example" {
//	  title = "Corporate LDAP"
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
	_ datasource.DataSource                     = &ldapAuthenticationBackendDataSource{}
	_ datasource.DataSourceWithConfigure        = &ldapAuthenticationBackendDataSource{}
	_ datasource.DataSourceWithConfigValidators = &ldapAuthenticationBackendDataSource{}
)

// ldapAuthenticationBackendDataSource implements the
// graylog_ldap_authentication_backend data source
type ldapAuthenticationBackendDataSource struct {
	client *client.GraylogClient
}

// ldapAuthenticationBackendDataSourceModel maps the schema. Servers
// reuses ldapServerModel (ldap_authentication_backend_resource.go) — a
// plain, resource-agnostic nested-element type.
type ldapAuthenticationBackendDataSourceModel struct {
	ID                    types.String      `tfsdk:"id"`
	Title                 types.String      `tfsdk:"title"`
	Description           types.String      `tfsdk:"description"`
	DefaultRoles          types.Set         `tfsdk:"default_roles"`
	DefaultUserTimezone   types.String      `tfsdk:"default_user_timezone"`
	Servers               []ldapServerModel `tfsdk:"servers"`
	TransportSecurity     types.String      `tfsdk:"transport_security"`
	VerifyCertificates    types.Bool        `tfsdk:"verify_certificates"`
	SystemUserDN          types.String      `tfsdk:"system_user_dn"`
	SystemUserPasswordSet types.Bool        `tfsdk:"system_user_password_set"`
	UserSearchBase        types.String      `tfsdk:"user_search_base"`
	UserSearchPattern     types.String      `tfsdk:"user_search_pattern"`
	UserUniqueIDAttribute types.String      `tfsdk:"user_unique_id_attribute"`
	UserNameAttribute     types.String      `tfsdk:"user_name_attribute"`
	UserFullNameAttribute types.String      `tfsdk:"user_full_name_attribute"`
	EmailAttributes       types.List        `tfsdk:"email_attributes"`
}

func NewLDAPAuthenticationBackendDataSource() datasource.DataSource {
	return &ldapAuthenticationBackendDataSource{}
}

// Metadata sets the data source type name: "graylog_ldap_authentication_backend"
func (d *ldapAuthenticationBackendDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ldap_authentication_backend"
}

// ConfigValidators requires exactly one of title/id — see package doc
// comment for why title alone can be ambiguous.
func (d *ldapAuthenticationBackendDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

// Schema defines the attributes. title/id are both Optional+Computed (see
// ConfigValidators).
func (d *ldapAuthenticationBackendDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog LDAP authentication service backend, looked up by title or id. Never exposes the bind password — only system_user_password_set, which tells you whether one is configured without revealing its value.",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the authentication backend to look up. Ambiguous if more than one backend shares this title (Graylog doesn't enforce uniqueness) — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned backend ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the authentication backend",
				Computed:    true,
			},
			"default_roles": schema.SetAttribute{
				Description: "IDs of the roles automatically granted to a user authenticating through this backend",
				Computed:    true,
				ElementType: types.StringType,
			},
			"default_user_timezone": schema.StringAttribute{
				Description: "Default timezone assigned to a user authenticating through this backend, if not otherwise set on their account",
				Computed:    true,
			},
			"servers": schema.ListNestedAttribute{
				Description: "LDAP servers tried, in order, for this backend",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"host": schema.StringAttribute{
							Description: "Hostname or IP address of the LDAP server.",
							Computed:    true,
						},
						"port": schema.Int64Attribute{
							Description: "Port of the LDAP server.",
							Computed:    true,
						},
					},
				},
			},
			"transport_security": schema.StringAttribute{
				Description: "Transport security for the LDAP connection: 'none', 'tls', or 'start_tls'",
				Computed:    true,
			},
			"verify_certificates": schema.BoolAttribute{
				Description: "Whether to verify the LDAP server's TLS certificate",
				Computed:    true,
			},
			"system_user_dn": schema.StringAttribute{
				Description: "Bind DN used to search the directory",
				Computed:    true,
			},
			"system_user_password_set": schema.BoolAttribute{
				Description: "Whether Graylog currently has a bind password set for this backend (never the value itself)",
				Computed:    true,
			},
			"user_search_base": schema.StringAttribute{
				Description: "Base DN to search for users under",
				Computed:    true,
			},
			"user_search_pattern": schema.StringAttribute{
				Description: "LDAP filter pattern used to find a user by their login name",
				Computed:    true,
			},
			"user_unique_id_attribute": schema.StringAttribute{
				Description: "LDAP attribute Graylog uses as a user's stable unique identifier",
				Computed:    true,
			},
			"user_name_attribute": schema.StringAttribute{
				Description: "LDAP attribute mapped to the Graylog username",
				Computed:    true,
			},
			"user_full_name_attribute": schema.StringAttribute{
				Description: "LDAP attribute mapped to the user's full name",
				Computed:    true,
			},
			"email_attributes": schema.ListAttribute{
				Description: "LDAP attributes tried, in order, for the user's email address",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *ldapAuthenticationBackendDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *ldapAuthenticationBackendDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config ldapAuthenticationBackendDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var backend *client.AuthenticationBackend
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		backend, err = d.client.GetAuthenticationBackend(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		backend, err = d.client.GetAuthenticationBackendByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading LDAP authentication backend",
			fmt.Sprintf("Could not read authentication backend with %s: %s", lookupDescription, err),
		)
		return
	}

	if backend == nil {
		resp.Diagnostics.AddError(
			"LDAP authentication backend not found",
			fmt.Sprintf("No authentication backend with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(backend.ID)
	config.Title = types.StringValue(backend.Title)
	config.Description = types.StringValue(backend.Description)

	defaultRoles, diags := types.SetValueFrom(ctx, types.StringType, backend.DefaultRoles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.DefaultRoles = defaultRoles

	if backend.DefaultUserTimezone == nil {
		config.DefaultUserTimezone = types.StringNull()
	} else {
		config.DefaultUserTimezone = types.StringValue(*backend.DefaultUserTimezone)
	}

	servers := make([]ldapServerModel, 0, len(backend.Config.Servers))
	for _, s := range backend.Config.Servers {
		servers = append(servers, ldapServerModel{
			Host: types.StringValue(s.Host),
			Port: types.Int64Value(s.Port),
		})
	}
	config.Servers = servers

	config.TransportSecurity = types.StringValue(backend.Config.TransportSecurity)
	config.VerifyCertificates = types.BoolValue(backend.Config.VerifyCertificates)
	config.SystemUserDN = types.StringValue(backend.Config.SystemUserDN)
	config.SystemUserPasswordSet = types.BoolValue(ldapPasswordIsSet(backend.Config.SystemUserPassword))
	config.UserSearchBase = types.StringValue(backend.Config.UserSearchBase)
	config.UserSearchPattern = types.StringValue(backend.Config.UserSearchPattern)
	config.UserUniqueIDAttribute = types.StringValue(backend.Config.UserUniqueIDAttribute)
	config.UserNameAttribute = types.StringValue(backend.Config.UserNameAttribute)
	config.UserFullNameAttribute = types.StringValue(backend.Config.UserFullNameAttribute)

	emailAttributes, emailDiags := types.ListValueFrom(ctx, types.StringType, backend.Config.EmailAttributes)
	resp.Diagnostics.Append(emailDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.EmailAttributes = emailAttributes

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
