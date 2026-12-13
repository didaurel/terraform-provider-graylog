// user_resource.go - Terraform resource for Graylog users
//
// Implements the full CRUD lifecycle:
// - Create: called when the resource is added to state
// - Read:   called to sync state with the real Graylog user
// - Update: called when attributes change
// - Delete: called when the resource is removed
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                = &userResource{}
	_ resource.ResourceWithConfigure   = &userResource{}
	_ resource.ResourceWithImportState = &userResource{}
)

// userResource implements the graylog_user resource
type userResource struct {
	client *client.GraylogClient
}

// userResourceModel maps the Terraform schema to Go types.
// Each field tagged with `tfsdk` corresponds to an attribute in the .tf file.
type userResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Username          types.String `tfsdk:"username"`
	Email             types.String `tfsdk:"email"`
	FirstName         types.String `tfsdk:"first_name"`
	LastName          types.String `tfsdk:"last_name"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.String `tfsdk:"password_wo_version"`
	Roles             types.Set    `tfsdk:"roles"`
}

// NewUserResource is the constructor called by the provider
func NewUserResource() resource.Resource {
	return &userResource{}
}

// Metadata sets the resource type name: "graylog_user"
func (r *userResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

// Schema defines the attributes available in the .tf file.
// This is what the user writes in their Terraform configuration.
func (r *userResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog user account",
		Attributes: map[string]schema.Attribute{
			// Graylog's update endpoint requires "id" in the request body,
			// not just the username in the URL path (confirmed via a real
			// 500 "state should be: hexString has 24 characters" error when
			// it was omitted) — so it has to round-trip through state.
			"id": schema.StringAttribute{
				Description: "Server-assigned user ID",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// username is the primary key — changing it forces resource recreation
			// because Graylog does not support renaming users
			"username": schema.StringAttribute{
				Description: "Unique username (cannot be changed after creation)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"email": schema.StringAttribute{
				Description: "Email address of the user",
				Required:    true,
			},
			// Graylog's user creation API requires first_name/last_name
			// separately — there is no full_name field on write, only a
			// read-only one Graylog computes from these two.
			"first_name": schema.StringAttribute{
				Description: "First name of the user",
				Required:    true,
			},
			"last_name": schema.StringAttribute{
				Description: "Last name of the user",
				Required:    true,
			},
			// WriteOnly: the framework never persists this value in plan
			// or state (requires Terraform/OpenTofu >= 1.11) — a real
			// improvement over a merely Sensitive string, which still
			// sits in plaintext in the state file. Since a write-only
			// value can't produce a diff by itself, password_wo_version
			// is the attribute that actually triggers Update when the
			// password changes (bump it to any new value).
			"password_wo": schema.StringAttribute{
				Description: "User password. WriteOnly: never stored in plan or state. Bump password_wo_version to apply a new value.",
				Required:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"password_wo_version": schema.StringAttribute{
				Description: "Arbitrary value; change it to signal that password_wo should be re-applied. Required because a write-only value alone never produces a diff.",
				Required:    true,
			},
			// Computed: Graylog always returns a roles array (empty if
			// none were assigned) — see graylog_role's description for why
			// this needs Computed too. Default to an empty set: confirmed
			// empirically (2026-12-13) that Graylog accepts and echoes
			// back "roles": [] as-is — no forced default role, no
			// validation error — so removing this attribute from config
			// should actually revoke every role, not silently keep
			// whatever was assigned before. Without a Default, an
			// Optional+Computed attribute with no plan modifier carries
			// the PRIOR STATE value forward when the config value is
			// null, same footgun as every other missing-Default case in
			// this provider — except here that means an admin role
			// staying granted after the user believed they'd removed it
			// from their .tf (audit n°17).
			"roles": schema.SetAttribute{
				Description: "Set of role names assigned to the user (e.g. 'Admin', 'Reader'). Defaults to an empty set (no roles) if omitted.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *userResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create builds a User from the plan and calls the API to create it
func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// password_wo is WriteOnly: the framework nulls it out of Plan (and
	// State) automatically, so the real value for this specific apply
	// must be read from Config instead — per HashiCorp's own framework
	// docs ("write-only argument values should be retrieved from the
	// configuration instead of the plan").
	var config userResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Convert the roles Set to a plain []string for the API
	roles, diags := setToStringSlice(ctx, plan.Roles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	user := &client.User{
		Username:  plan.Username.ValueString(),
		Email:     plan.Email.ValueString(),
		FirstName: plan.FirstName.ValueString(),
		LastName:  plan.LastName.ValueString(),
		Password:  config.PasswordWO.ValueString(),
		Roles:     roles,
		// This resource manages authorization via Roles, not Graylog's
		// legacy direct-permission field — but the server still requires
		// a non-null (possibly empty) list on write (see client.User).
		Permissions: []string{},
	}

	created, err := r.client.CreateUser(ctx, user)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating user",
			fmt.Sprintf("Could not create user %s: %s", plan.Username.ValueString(), err),
		)
		return
	}

	// Update state with the API response. password_wo is left as-is (the
	// framework already nulled it in plan; mapUserToState never touches
	// it) and password_wo_version is a normal attribute that round-trips
	// from plan automatically.
	r.mapUserToState(ctx, created, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current user from Graylog and updates the Terraform state
func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	user, err := r.client.GetUser(ctx, state.Username.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading user",
			fmt.Sprintf("Could not read user %s: %s", state.Username.ValueString(), err),
		)
		return
	}

	// If the user was deleted outside Terraform, remove it from state
	if user == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapUserToState(ctx, user, &state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// See Create: password_wo must come from Config, not Plan.
	var config userResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	roles, diags := setToStringSlice(ctx, plan.Roles)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	user := &client.User{
		ID:          state.ID.ValueString(),
		Username:    plan.Username.ValueString(),
		Email:       plan.Email.ValueString(),
		FirstName:   plan.FirstName.ValueString(),
		LastName:    plan.LastName.ValueString(),
		Roles:       roles,
		Permissions: []string{},
	}

	updated, err := r.client.UpdateUser(ctx, state.ID.ValueString(), user)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating user",
			fmt.Sprintf("Could not update user %s: %s", plan.Username.ValueString(), err),
		)
		return
	}

	// password_wo_version is the only thing that can signal a password
	// change (a WriteOnly value can't produce a diff by itself) — confirmed
	// empirically that UpdateUser's PUT /users/{id} silently ignores a
	// password field, so this is a separate call, and only made when the
	// version actually changed (not on every update, e.g. an email-only
	// change shouldn't resend the password).
	if plan.PasswordWOVersion.ValueString() != state.PasswordWOVersion.ValueString() {
		if err := r.client.ChangePassword(ctx, state.ID.ValueString(), config.PasswordWO.ValueString()); err != nil {
			resp.Diagnostics.AddError(
				"Error changing user password",
				fmt.Sprintf("Could not change password for user %s: %s", plan.Username.ValueString(), err),
			)
			// The user-detail update above already succeeded — fall
			// through and persist that (adding an error diagnostic
			// doesn't prevent a partial State.Set), but keep the OLD
			// password_wo_version so only the password rotation, not the
			// whole update, gets retried on the next apply.
			plan.PasswordWOVersion = state.PasswordWOVersion
		}
	}

	r.mapUserToState(ctx, updated, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the user from Graylog
func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteUser(ctx, state.Username.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting user",
			fmt.Sprintf("Could not delete user %s: %s", state.Username.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_user.example <username>`
func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("username"), req, resp)
}

// mapUserToState maps API response fields to the Terraform state model.
// password_wo/password_wo_version are intentionally untouched: the API
// never returns the password, and the framework already handles nulling
// password_wo out of state on its own.
func (r *userResource) mapUserToState(ctx context.Context, user *client.User, model *userResourceModel, diags *diag.Diagnostics) {
	model.ID = types.StringValue(user.ID)
	model.Username = types.StringValue(user.Username)
	model.Email = types.StringValue(user.Email)
	model.FirstName = types.StringValue(user.FirstName)
	model.LastName = types.StringValue(user.LastName)

	rolesSet, d := types.SetValueFrom(ctx, types.StringType, user.Roles)
	diags.Append(d...)
	model.Roles = rolesSet
}

// setToStringSlice converts a types.Set to a plain []string
func setToStringSlice(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return []string{}, nil
	}

	var elements []types.String
	diags := set.ElementsAs(ctx, &elements, false)

	result := make([]string, len(elements))
	for i, e := range elements {
		result[i] = e.ValueString()
	}

	return result, diags
}
