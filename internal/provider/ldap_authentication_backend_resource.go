// ldap_authentication_backend_resource.go - Terraform resource for Graylog
// LDAP authentication service backends (see
// internal/client/authentication_backends.go's doc comment for the full
// empirical basis). This is the modern equivalent of a since-unmaintained
// community provider's "ldap_setting" resource — scoped to LDAP only, even
// though the underlying API also supports other backend types (e.g. Active
// Directory), since only LDAP has been empirically verified so far.
//
// system_user_password_wo is WriteOnly (same idiom as graylog_input's
// secret_configuration and graylog_event_notification's secret_configuration),
// not just Sensitive — audit n°28's finding on the first version of this
// resource, which stored it in plaintext in state via a plain Sensitive
// string. Confirmed empirically (2026-12-16) that Graylog CLEARS the bind
// password when a PUT omits it entirely (is_set flips to false right in
// the PUT response, same behavior as graylog_event_notification's
// secret_configuration, NOT graylog_input's, which preserves an omitted
// field) — so, like event_notification's secret_configuration,
// system_user_password_wo must be resent on every Update for as long as
// it should stay set, not just when system_user_password_wo_version
// changes. Unlike lookup_data_adapter's secret_configuration, Graylog's
// response DOES carry a live is_set signal here (system_user_password_set,
// Computed, read from it on every Read), so ModifyPlan's clearing warning is
// based on server truth rather than what this provider last sent.
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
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
	_ resource.Resource                     = &ldapAuthenticationBackendResource{}
	_ resource.ResourceWithConfigure        = &ldapAuthenticationBackendResource{}
	_ resource.ResourceWithImportState      = &ldapAuthenticationBackendResource{}
	_ resource.ResourceWithModifyPlan       = &ldapAuthenticationBackendResource{}
	_ resource.ResourceWithConfigValidators = &ldapAuthenticationBackendResource{}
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
	ID                      types.String      `tfsdk:"id"`
	Title                   types.String      `tfsdk:"title"`
	Description             types.String      `tfsdk:"description"`
	DefaultRoles            types.Set         `tfsdk:"default_roles"`
	DefaultRoleIDs          types.Set         `tfsdk:"default_role_ids"`
	DefaultUserTimezone     types.String      `tfsdk:"default_user_timezone"`
	Servers                 []ldapServerModel `tfsdk:"servers"`
	TransportSecurity       types.String      `tfsdk:"transport_security"`
	VerifyCertificates      types.Bool        `tfsdk:"verify_certificates"`
	SystemUserDN            types.String      `tfsdk:"system_user_dn"`
	SystemUserPasswordWO    types.String      `tfsdk:"system_user_password_wo"`
	SystemUserPasswordWOVer types.String      `tfsdk:"system_user_password_wo_version"`
	SystemUserPasswordSet   types.Bool        `tfsdk:"system_user_password_set"`
	UserSearchBase          types.String      `tfsdk:"user_search_base"`
	UserSearchPattern       types.String      `tfsdk:"user_search_pattern"`
	UserUniqueIDAttribute   types.String      `tfsdk:"user_unique_id_attribute"`
	UserNameAttribute       types.String      `tfsdk:"user_name_attribute"`
	UserFullNameAttribute   types.String      `tfsdk:"user_full_name_attribute"`
	EmailAttributes         types.List        `tfsdk:"email_attributes"`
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
				Description: "Roles automatically granted to a user authenticating through this backend, each given by name (e.g. \"Reader\") or by ID (e.g. graylog_role.x.id). Names are converted to IDs before being sent, since Graylog only applies role IDs here; an unknown name or ID fails the plan. Defaults to an empty set.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
			},
			// Set by ModifyPlan from default_roles (resolved to IDs), and
			// read back from Graylog: a difference between the two (e.g. a
			// role name stored as is by 0.1.8, which Graylog ignores)
			// shows up as a planned update that fixes it.
			"default_role_ids": schema.SetAttribute{
				Description: "Role IDs Graylog actually stores for default_roles (computed).",
				Computed:    true,
				ElementType: types.StringType,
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
			// WriteOnly — see the package doc comment for the empirical
			// basis (Graylog clears this on an omitted PUT, so it must be
			// resent every update) and why that rules out graylog_input's
			// "only resend on version change" idiom in favor of
			// graylog_event_notification's "resend unconditionally" one.
			"system_user_password_wo": schema.StringAttribute{
				Description: "Bind password for system_user_dn. WriteOnly: never stored in plan or state. Leave unset (or \"\") for anonymous bind. Graylog clears the backend's bind password if this is omitted on an update (confirmed empirically) — it must be resent on every apply for as long as it should stay set, not just when system_user_password_wo_version changes. See system_user_password_set and ModifyPlan's clearing warning.",
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"system_user_password_wo_version": schema.StringAttribute{
				Description: "Arbitrary value paired with system_user_password_wo; bump it to signal that the password should be considered changed even if nothing else about this resource is. Required whenever system_user_password_wo is set (including to an explicit \"\").",
				Optional:    true,
			},
			// Computed from Graylog's own is_set signal on every Read —
			// unlike graylog_lookup_data_adapter's secret_keys_set, this
			// reflects server truth, not just what this provider last
			// sent (there's a real is_set field here, confirmed
			// empirically — see the package doc comment). Deliberately no
			// UseStateForUnknown: this DOES change across an Update that
			// sets or clears the password, same reasoning as every other
			// secret-tracking Computed attribute in this provider.
			"system_user_password_set": schema.BoolAttribute{
				Description: "Whether Graylog currently has a bind password set for this backend (never the value itself) — read from the server's own is_set signal, used by ModifyPlan's clearing warning.",
				Computed:    true,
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

// ConfigValidators requires system_user_password_wo_version whenever
// system_user_password_wo is set — same reasoning as
// graylog_input/graylog_event_notification/graylog_lookup_data_adapter.
func (r *ldapAuthenticationBackendResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.RequiredTogether(
			path.MatchRoot("system_user_password_wo"),
			path.MatchRoot("system_user_password_wo_version"),
		),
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

	// system_user_password_wo is WriteOnly: the framework nulls it out of
	// Plan, so the real value for this apply must come from Config
	// instead — same reasoning as graylog_input/graylog_event_notification.
	var config ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	roles, roleIDs, diags := r.resolveDefaultRoles(ctx, plan.DefaultRoles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	backend, diags := backendFromModel(ctx, &plan, config.SystemUserPasswordWO, roleIDs)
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

	diags = mapBackendToState(ctx, created, &plan, roles)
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

	var roles []client.AuthzRole
	if len(backend.DefaultRoles) > 0 {
		roles, err = r.client.ListAuthzRoles(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing roles", fmt.Sprintf("Could not list roles to map default_roles: %s", err))
			return
		}
	}

	diags := mapBackendToState(ctx, backend, &state, roles)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API. system_user_password_wo
// is resent unconditionally whenever it's set in config — NOT gated on
// system_user_password_wo_version having changed, unlike
// graylog_input's secret_configuration — see the package doc comment for
// why (Graylog clears an omitted password here, it does not preserve it).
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

	// See Create: system_user_password_wo must come from Config, not Plan.
	var config ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	roles, roleIDs, diags := r.resolveDefaultRoles(ctx, plan.DefaultRoles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	backend, diags := backendFromModel(ctx, &plan, config.SystemUserPasswordWO, roleIDs)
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

	diags = mapBackendToState(ctx, updated, &plan, roles)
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
// system_user_password_wo cannot be recovered from the API (write-only) —
// system_user_password_set still reflects reality via is_set, but the
// password itself must be re-applied explicitly (with a bumped
// system_user_password_wo_version) to be managed going forward.
func (r *ldapAuthenticationBackendResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ModifyPlan warns, on an actual Update, about a bind password Graylog is
// about to clear: system_user_password_wo must be resent every update for
// it to stay set (see the package doc comment), so any Update that omits
// it while Graylog currently has one set WILL clear it, not just an
// Update that happens to touch some other secret-adjacent attribute.
func (r *ldapAuthenticationBackendResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Destroy: no plan to modify.
	if req.Plan.Raw.IsNull() {
		return
	}

	r.planDefaultRoleIDs(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		return
	}

	var config ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Unknown (e.g. derived from a resource not yet applied): can't tell
	// yet whether a password will actually be provided, so neither the
	// correction below nor the clearing warning can be computed reliably
	// without risking a false positive (audit n°29's finding) — skip
	// both. ModifyPlan runs again with the real value at apply time
	// (Terraform re-plans once dependencies resolve), not on some
	// separate future "plan".
	if config.SystemUserPasswordWO.IsUnknown() {
		return
	}
	provided := !config.SystemUserPasswordWO.IsNull()

	// Proactive correction: system_user_password_wo is resent on every
	// Update regardless of what else is changing (see the package doc
	// comment), so system_user_password_set's real post-apply value is
	// knowable from config alone — "" means an anonymous bind (is_set:
	// false), anything else means is_set: true. Without this, a password
	// cleared OUTSIDE Terraform (e.g. the Graylog UI) is never
	// re-detected as something to fix: refresh picks up the new is_set
	// into state, but a bare Computed attribute changing on refresh
	// alone produces no diff, so the plan would stay empty and the real
	// password would never actually get resent (audit n°29's finding).
	// Also gives this value at plan time on Create, not just Update —
	// same idea as graylog_pipeline_rule/graylog_pipeline's title.
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("system_user_password_set"),
		types.BoolValue(provided && config.SystemUserPasswordWO.ValueString() != ""))...)

	// Clearing warning only applies to an actual Update: Create has no
	// prior state. The no-op check compares resp.Plan (the corrected
	// plan, after the SetAttribute above), not req.Plan — audit n°30's
	// finding: comparing the ORIGINAL incoming plan meant the correction
	// itself (true -> false, with nothing else changing) was exactly the
	// one case this check would wrongly call a no-op, skipping the
	// warning for precisely the scenario it exists to catch (an import,
	// or a password set via the Graylog UI, with system_user_password_wo
	// left unset in config).
	if req.State.Raw.IsNull() || resp.Plan.Raw.Equal(req.State.Raw) {
		return
	}

	var state ldapAuthenticationBackendResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !provided && state.SystemUserPasswordSet.ValueBool() {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("system_user_password_wo"),
			"Password will be cleared",
			"system_user_password_wo isn't set for this apply, but Graylog currently has a bind password set for this backend; this field must be resent on every update to stay set (Graylog clears it when omitted), so this apply will clear it. Include it (with a bumped system_user_password_wo_version) if it should stay set.",
		)
	}
}

// backendFromModel converts the Terraform plan into the API struct.
// password is system_user_password_wo's real value, read from Config by
// the caller (WriteOnly, never present on model itself).
func backendFromModel(ctx context.Context, model *ldapAuthenticationBackendResourceModel, password types.String, defaultRoleIDs []string) (*client.AuthenticationBackend, diag.Diagnostics) {
	var diags diag.Diagnostics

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
		DefaultRoles:        defaultRoleIDs,
		DefaultUserTimezone: defaultUserTimezone,
		Config: client.LDAPBackendConfig{
			Type:                  "ldap",
			Servers:               servers,
			TransportSecurity:     model.TransportSecurity.ValueString(),
			VerifyCertificates:    model.VerifyCertificates.ValueBool(),
			SystemUserDN:          model.SystemUserDN.ValueString(),
			SystemUserPassword:    password.ValueString(),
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

// ldapPasswordIsSet reads the {"is_set": bool} shape Graylog always
// echoes back for config.system_user_password (see the client package's
// doc comment) — false for anything unexpected rather than erroring,
// since this is purely informational.
func ldapPasswordIsSet(raw interface{}) bool {
	m, ok := raw.(map[string]interface{})
	if !ok {
		return false
	}
	isSet, _ := m["is_set"].(bool)
	return isSet
}

// mapBackendToState maps API response fields to the Terraform state
// model. Deliberately does NOT set model.SystemUserPasswordWO (WriteOnly,
// never populated from a response) — system_user_password_set is the
// read-back signal instead, from Graylog's own is_set.
//
// roles is the role list default_roles is mapped against (see
// roleRefsForState); model.DefaultRoles, read before being overwritten,
// decides which form (name or ID) each role keeps in state.
func mapBackendToState(ctx context.Context, backend *client.AuthenticationBackend, model *ldapAuthenticationBackendResourceModel, roles []client.AuthzRole) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(backend.ID)
	model.Title = types.StringValue(backend.Title)
	model.Description = types.StringValue(backend.Description)

	prior, priorDiags := extractStringSet(ctx, model.DefaultRoles)
	diags.Append(priorDiags...)
	storedIDs := backend.DefaultRoles
	if storedIDs == nil {
		storedIDs = []string{}
	}
	defaultRoles, rolesDiags := types.SetValueFrom(ctx, types.StringType, roleRefsForState(storedIDs, prior, roles))
	diags.Append(rolesDiags...)
	model.DefaultRoles = defaultRoles
	defaultRoleIDs, idsDiags := types.SetValueFrom(ctx, types.StringType, storedIDs)
	diags.Append(idsDiags...)
	model.DefaultRoleIDs = defaultRoleIDs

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
	model.SystemUserPasswordSet = types.BoolValue(ldapPasswordIsSet(backend.Config.SystemUserPassword))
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

// resolveDefaultRoles converts default_roles (names or IDs) to role IDs,
// returning the role list it used too (nil when default_roles is empty:
// no API call needed).
func (r *ldapAuthenticationBackendResource) resolveDefaultRoles(ctx context.Context, defaultRoles types.Set) ([]client.AuthzRole, []string, diag.Diagnostics) {
	var diags diag.Diagnostics
	refs, refsDiags := extractStringSet(ctx, defaultRoles)
	diags.Append(refsDiags...)
	if diags.HasError() || len(refs) == 0 {
		return nil, []string{}, diags
	}
	roles, err := r.client.ListAuthzRoles(ctx)
	if err != nil {
		diags.AddError("Error listing roles", fmt.Sprintf("Could not list roles to resolve default_roles: %s", err))
		return nil, nil, diags
	}
	ids, err := resolveRoleRefs(refs, roles)
	if err != nil {
		diags.AddAttributeError(path.Root("default_roles"), "Invalid default_roles", err.Error())
		return nil, nil, diags
	}
	return roles, ids, diags
}

// planDefaultRoleIDs sets the planned default_role_ids to default_roles
// resolved to IDs (unknown while default_roles is). When that differs from
// the IDs Graylog stores, the plan shows an update, which is how a role
// name stored by 0.1.8 (ignored by Graylog) gets fixed. It also makes an
// unknown name or ID fail at plan time rather than at apply.
func (r *ldapAuthenticationBackendResource) planDefaultRoleIDs(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Provider not configured yet (e.g. a terraform validate run with no
	// credentials available): nothing to resolve roles against, so
	// default_role_ids stays unknown in the plan. Same guard as
	// graylog_input's ModifyPlan.
	if r.client == nil {
		return
	}
	var defaultRoles types.Set
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("default_roles"), &defaultRoles)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idsPath := path.Root("default_role_ids")
	if !setFullyKnown(defaultRoles) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, idsPath, types.SetUnknown(types.StringType))...)
		return
	}
	_, ids, diags := r.resolveDefaultRoles(ctx, defaultRoles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSet, diags := types.SetValueFrom(ctx, types.StringType, ids)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, idsPath, idSet)...)
}

// setFullyKnown reports whether set and every element are known (an
// element can be unknown while the set itself isn't, e.g. a role ID from a
// role not created yet).
func setFullyKnown(set types.Set) bool {
	if set.IsUnknown() {
		return false
	}
	for _, e := range set.Elements() {
		if e.IsUnknown() {
			return false
		}
	}
	return true
}
