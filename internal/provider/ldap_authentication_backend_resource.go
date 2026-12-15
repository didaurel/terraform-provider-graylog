// ldap_authentication_backend_resource.go - Terraform resource for Graylog
// LDAP authentication service backends (see
// internal/client/authentication_backends.go's doc comment for the full
// empirical basis). This is the modern equivalent of a since-unmaintained
// community provider's "ldap_setting" resource — scoped to LDAP only, even
// though the underlying API also supports other backend types (e.g. Active
// Directory), since only LDAP has been empirically verified so far.
//
// system_user_password is a genuine write-only secret: Graylog never
// echoes the real value back (see the client package's doc comment), so
// Read must not overwrite it from the API response — doing so would wipe
// it to empty on every refresh. Instead, Read preserves whatever value is
// already in state, the standard pattern for a field the server
// legitimately cannot give back.
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &ldapAuthenticationBackendResource{}
	_ resource.ResourceWithConfigure   = &ldapAuthenticationBackendResource{}
	_ resource.ResourceWithImportState = &ldapAuthenticationBackendResource{}
)

// ldapAuthenticationBackendResource implements the
// graylog_ldap_authentication_backend resource.
type ldapAuthenticationBackendResource struct {
	client *client.GraylogClient
}

// ldapServerModel maps one element of the "servers" list.
type ldapServerModel struct {
	Host types.String `tfsdk:"host"`
	Port types.Int64  `tfsdk:"port"`
}

// ldapAuthenticationBackendResourceModel maps the Terraform schema to Go types.
type ldapAuthenticationBackendResourceModel struct {
	ID                    types.String      `tfsdk:"id"`
	Title                 types.String      `tfsdk:"title"`
	Description           types.String      `tfsdk:"description"`
	DefaultRoles          types.Set         `tfsdk:"default_roles"`
	DefaultUserTimezone   types.String      `tfsdk:"default_user_timezone"`
	Servers               []ldapServerModel `tfsdk:"servers"`
	TransportSecurity     types.String      `tfsdk:"transport_security"`
	VerifyCertificates    types.Bool        `tfsdk:"verify_certificates"`
	SystemUserDN          types.String      `tfsdk:"system_user_dn"`
	SystemUserPassword    types.String      `tfsdk:"system_user_password"`
	UserSearchBase        types.String      `tfsdk:"user_search_base"`
	UserSearchPattern     types.String      `tfsdk:"user_search_pattern"`
	UserUniqueIDAttribute types.String      `tfsdk:"user_unique_id_attribute"`
	UserNameAttribute     types.String      `tfsdk:"user_name_attribute"`
	UserFullNameAttribute types.String      `tfsdk:"user_full_name_attribute"`
	EmailAttributes       types.List        `tfsdk:"email_attributes"`
}

// NewLDAPAuthenticationBackendResource is the constructor called by the provider
func NewLDAPAuthenticationBackendResource() resource.Resource {
	return &ldapAuthenticationBackendResource{}
}

// Metadata sets the resource type name: "graylog_ldap_authentication_backend"
func (r *ldapAuthenticationBackendResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ldap_authentication_backend"
}

// Schema defines the resource's schema
func (r *ldapAuthenticationBackendResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog LDAP authentication service backend (/system/authentication/services/backends, config.type=\"ldap\"). Only one backend can be active at a time on a Graylog cluster; this resource does not manage which one is active.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned backend ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the authentication backend",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the authentication backend. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"default_roles": schema.SetAttribute{
				Description: "Roles automatically granted to a user authenticating through this backend. Defaults to an empty set.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
			},
			"default_user_timezone": schema.StringAttribute{
				Description: "Default timezone assigned to a user authenticating through this backend, if not otherwise set on their account. Defaults to null (no override).",
				Optional:    true,
			},
			"servers": schema.ListNestedAttribute{
				Description: "LDAP servers to try, in order, for this backend. Use a single entry for a non-failover setup.",
				Required:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"host": schema.StringAttribute{
							Description: "Hostname or IP address of the LDAP server.",
							Required:    true,
						},
						"port": schema.Int64Attribute{
							Description: "Port of the LDAP server (389 for plaintext/StartTLS, 636 for LDAPS).",
							Required:    true,
						},
					},
				},
			},
			"transport_security": schema.StringAttribute{
				Description: "Transport security for the LDAP connection: 'none', 'tls', or 'start_tls'.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.OneOf("none", "tls", "start_tls"),
				},
			},
			"verify_certificates": schema.BoolAttribute{
				Description: "Whether to verify the LDAP server's TLS certificate. Defaults to true.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"system_user_dn": schema.StringAttribute{
				Description: "Bind DN used to search the directory. Defaults to \"\" (anonymous bind).",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			// Genuine write-only secret — see the package doc comment.
			// Optional, not Optional+Computed: there is no server value to
			// compute a default from, and "" (anonymous bind) is itself a
			// meaningful, intentional value, not an absence to fall back
			// from.
			"system_user_password": schema.StringAttribute{
				Description: "Bind password for system_user_dn. Defaults to \"\" (anonymous bind, paired with an empty system_user_dn). Graylog never returns this value back once set (confirmed empirically — responses only indicate whether one is set), so this provider cannot detect out-of-band drift on this one attribute; it always sends the configured value on create/update.",
				Optional:    true,
				Sensitive:   true,
			},
			"user_search_base": schema.StringAttribute{
				Description: "Base DN to search for users under (e.g. 'ou=users,dc=example,dc=com').",
				Required:    true,
			},
			"user_search_pattern": schema.StringAttribute{
				Description: "LDAP filter pattern used to find a user by their login name, with '{0}' as the placeholder (e.g. '(uid={0})').",
				Required:    true,
			},
			"user_unique_id_attribute": schema.StringAttribute{
				Description: "LDAP attribute Graylog uses as a user's stable unique identifier. Defaults to 'entryUUID'.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("entryUUID"),
			},
			"user_name_attribute": schema.StringAttribute{
				Description: "LDAP attribute mapped to the Graylog username (e.g. 'uid').",
				Required:    true,
			},
			"user_full_name_attribute": schema.StringAttribute{
				Description: "LDAP attribute mapped to the user's full name (e.g. 'cn').",
				Required:    true,
			},
			"email_attributes": schema.ListAttribute{
				Description: "LDAP attributes tried, in order, for the user's email address. Defaults to ['mail', 'rfc822Mailbox'].",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default: listdefault.StaticValue(types.ListValueMust(types.StringType, []attr.Value{
					types.StringValue("mail"),
					types.StringValue("rfc822Mailbox"),
				})),
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *ldapAuthenticationBackendResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new LDAP authentication backend in Graylog
func (r *ldapAuthenticationBackendResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	backend, diags := backendFromModel(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateAuthenticationBackend(ctx, backend)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating LDAP authentication backend",
			fmt.Sprintf("Could not create LDAP authentication backend %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	diags = mapBackendToState(created, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current backend from Graylog and updates the Terraform state
func (r *ldapAuthenticationBackendResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	backend, err := r.client.GetAuthenticationBackend(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading LDAP authentication backend",
			fmt.Sprintf("Could not read LDAP authentication backend %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if backend == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	// Preserve system_user_password across refresh — see the package doc
	// comment. mapBackendToState never touches it, so state's existing
	// value survives into the merged model below, untouched.
	diags := mapBackendToState(backend, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *ldapAuthenticationBackendResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	backend, diags := backendFromModel(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateAuthenticationBackend(ctx, state.ID.ValueString(), backend)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating LDAP authentication backend",
			fmt.Sprintf("Could not update LDAP authentication backend %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags = mapBackendToState(updated, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the backend from Graylog
func (r *ldapAuthenticationBackendResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteAuthenticationBackend(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting LDAP authentication backend",
			fmt.Sprintf("Could not delete LDAP authentication backend %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_ldap_authentication_backend.example <id>`.
// system_user_password cannot be recovered from the API (write-only, see
// the package doc comment) — an imported resource's first plan will show
// it changing from "" to whatever the real config sets, which is expected.
func (r *ldapAuthenticationBackendResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// backendFromModel converts the Terraform plan into the API struct.
func backendFromModel(ctx context.Context, model *ldapAuthenticationBackendResourceModel) (*client.AuthenticationBackend, diag.Diagnostics) {
	var diags diag.Diagnostics

	defaultRoles, rolesDiags := extractStringSet(ctx, model.DefaultRoles)
	diags.Append(rolesDiags...)

	emailAttributes, emailDiags := extractStringList(ctx, model.EmailAttributes)
	diags.Append(emailDiags...)
	if diags.HasError() {
		return nil, diags
	}

	servers := make([]client.LDAPServer, 0, len(model.Servers))
	for _, s := range model.Servers {
		servers = append(servers, client.LDAPServer{
			Host: s.Host.ValueString(),
			Port: s.Port.ValueInt64(),
		})
	}

	var defaultUserTimezone *string
	if !model.DefaultUserTimezone.IsNull() {
		v := model.DefaultUserTimezone.ValueString()
		defaultUserTimezone = &v
	}

	backend := &client.AuthenticationBackend{
		Title:               model.Title.ValueString(),
		Description:         model.Description.ValueString(),
		DefaultRoles:        defaultRoles,
		DefaultUserTimezone: defaultUserTimezone,
		Config: client.LDAPBackendConfig{
			Type:                  "ldap",
			Servers:               servers,
			TransportSecurity:     model.TransportSecurity.ValueString(),
			VerifyCertificates:    model.VerifyCertificates.ValueBool(),
			SystemUserDN:          model.SystemUserDN.ValueString(),
			SystemUserPassword:    model.SystemUserPassword.ValueString(),
			UserSearchBase:        model.UserSearchBase.ValueString(),
			UserSearchPattern:     model.UserSearchPattern.ValueString(),
			UserUniqueIDAttribute: model.UserUniqueIDAttribute.ValueString(),
			UserNameAttribute:     model.UserNameAttribute.ValueString(),
			UserFullNameAttribute: model.UserFullNameAttribute.ValueString(),
			EmailAttributes:       emailAttributes,
		},
	}
	return backend, diags
}

// mapBackendToState maps API response fields to the Terraform state model.
// Deliberately does NOT touch model.SystemUserPassword — see the package
// doc comment.
func mapBackendToState(backend *client.AuthenticationBackend, model *ldapAuthenticationBackendResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(backend.ID)
	model.Title = types.StringValue(backend.Title)
	model.Description = types.StringValue(backend.Description)

	defaultRoles, rolesDiags := types.SetValueFrom(context.Background(), types.StringType, backend.DefaultRoles)
	diags.Append(rolesDiags...)
	model.DefaultRoles = defaultRoles

	if backend.DefaultUserTimezone == nil {
		model.DefaultUserTimezone = types.StringNull()
	} else {
		model.DefaultUserTimezone = types.StringValue(*backend.DefaultUserTimezone)
	}

	servers := make([]ldapServerModel, 0, len(backend.Config.Servers))
	for _, s := range backend.Config.Servers {
		servers = append(servers, ldapServerModel{
			Host: types.StringValue(s.Host),
			Port: types.Int64Value(s.Port),
		})
	}
	model.Servers = servers

	model.TransportSecurity = types.StringValue(backend.Config.TransportSecurity)
	model.VerifyCertificates = types.BoolValue(backend.Config.VerifyCertificates)
	model.SystemUserDN = types.StringValue(backend.Config.SystemUserDN)
	model.UserSearchBase = types.StringValue(backend.Config.UserSearchBase)
	model.UserSearchPattern = types.StringValue(backend.Config.UserSearchPattern)
	model.UserUniqueIDAttribute = types.StringValue(backend.Config.UserUniqueIDAttribute)
	model.UserNameAttribute = types.StringValue(backend.Config.UserNameAttribute)
	model.UserFullNameAttribute = types.StringValue(backend.Config.UserFullNameAttribute)

	emailAttributes, emailDiags := types.ListValueFrom(context.Background(), types.StringType, backend.Config.EmailAttributes)
	diags.Append(emailDiags...)
	model.EmailAttributes = emailAttributes

	return diags
}
