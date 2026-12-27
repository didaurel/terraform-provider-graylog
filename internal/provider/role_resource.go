// role_resource.go - Terraform resource for Graylog roles
//
// A Terraform resource implements the CRUD lifecycle:
// - Create: called when the resource is added to the state
// - Read: called to sync the state with reality
// - Update: called when attributes change
// - Delete: called when the resource is removed
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Ensures roleResource implements the required interfaces
var (
	_ resource.Resource                = &roleResource{}
	_ resource.ResourceWithConfigure   = &roleResource{}
	_ resource.ResourceWithImportState = &roleResource{}
)

// roleResource implements the graylog_role resource
type roleResource struct {
	// client is the Graylog API client, configured by the provider
	client *client.GraylogClient
}

// roleResourceModel is the Terraform data model for a role
// The `tfsdk` tags map the .tf file attributes to the Go fields
type roleResourceModel struct {
	// ID is Graylog's role ID, what other objects reference (computed)
	ID types.String `tfsdk:"id"`
	// Name is the role's unique identifier (primary key)
	Name types.String `tfsdk:"name"`
	// Description of the role
	Description types.String `tfsdk:"description"`
	// Permissions is the set of granted permissions
	Permissions types.Set `tfsdk:"permissions"`
	// ReadOnly indicates whether the role is read-only (built-in)
	ReadOnly types.Bool `tfsdk:"read_only"`
}

// NewRoleResource creates a new instance of the resource
func NewRoleResource() resource.Resource {
	return &roleResource{}
}

// Metadata sets the resource's name
func (r *roleResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	// TypeName will be "graylog_role" (provider prefix + "_role")
	resp.TypeName = req.ProviderTypeName + "_role"
}

// Schema defines the resource's schema (available attributes)
func (r *roleResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog role",
		Attributes: map[string]schema.Attribute{
			// The name stays this resource's import key; id is read from
			// /authz/roles, since /roles/{name} doesn't return it.
			// UseStateForUnknown: a role can't be renamed (name forces a
			// replacement), so its ID never changes in place.
			"id": schema.StringAttribute{
				Description: "Graylog's ID for the role (computed). This is what other objects reference, e.g. graylog_ldap_authentication_backend's default_roles.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the role",
				Required:    true,
				// PlanModifiers define the behavior when the value changes
				PlanModifiers: []planmodifier.String{
					// RequiresReplace forces recreation if the name changes,
					// because Graylog does not allow renaming a role
					stringplanmodifier.RequiresReplace(),
				},
			},
			// Computed: Graylog always returns a description (an empty
			// string if none was set) — without this, leaving description
			// unset in config causes a "provider produced inconsistent
			// result" apply failure (found via a real acceptance test on
			// an analogous field, graylog_extractor's condition_value).
			"description": schema.StringAttribute{
				Description: "Description of the role. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"permissions": schema.SetAttribute{
				Description: "Set of permissions (e.g. 'streams:read', 'dashboards:*')",
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					permissionsValidator{},
				},
			},
			// UseStateForUnknown: this never changes after creation, so
			// there's no reason for every subsequent plan to show it as
			// "(known after apply)".
			"read_only": schema.BoolAttribute{
				Description: "Whether the role is read-only (computed by Graylog)",
				Computed:    true, // Computed = value set by the provider, not the user
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *roleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new role in Graylog
func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	// 1. Read the configuration from the Terraform plan
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Convert the Terraform model to the API struct
	permissions, diags := extractStringSet(ctx, plan.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	role := &client.Role{
		Name:        plan.Name.ValueString(),
		Description: descriptionValue(plan.Description),
		Permissions: permissions,
	}

	// 3. Call the Graylog API to create the role
	createdRole, err := r.client.CreateRole(ctx, role)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating role",
			fmt.Sprintf("Could not create role %s: %s", plan.Name.ValueString(), err),
		)
		return
	}

	// 4. Update the state with the values returned by the API
	plan.ReadOnly = types.BoolValue(createdRole.ReadOnly)
	resp.Diagnostics.Append(r.setRoleID(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 5. Save the state
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog
func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	// 1. Read the current state
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Fetch the role from the API
	role, err := r.client.GetRole(ctx, state.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading role",
			fmt.Sprintf("Could not read role %s: %s", state.Name.ValueString(), err),
		)
		return
	}

	// 3. If the role no longer exists, remove it from the state
	if role == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	// 4. Update the state with the API values
	state.Name = types.StringValue(role.Name)
	state.Description = types.StringValue(role.Description)
	state.ReadOnly = types.BoolValue(role.ReadOnly)
	resp.Diagnostics.Append(r.setRoleID(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Convert permissions to types.Set
	permissionsSet, diags := types.SetValueFrom(ctx, types.StringType, role.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Permissions = permissionsSet

	// 5. Save the state
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update updates an existing role
func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// 1. Read the plan (new values) and the state (current values)
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Prepare the update
	permissions, diags := extractStringSet(ctx, plan.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	role := &client.Role{
		Name:        plan.Name.ValueString(),
		Description: descriptionValue(plan.Description),
		Permissions: permissions,
	}

	// 3. Call the API to update
	updatedRole, err := r.client.UpdateRole(ctx, plan.Name.ValueString(), role)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating role",
			fmt.Sprintf("Could not update role %s: %s", plan.Name.ValueString(), err),
		)
		return
	}

	// 4. Update the state. The ID is looked up again rather than taken from
	// state: a 0.1.x state has none, and with -refresh=false the plan's id
	// would still be unknown here.
	plan.ReadOnly = types.BoolValue(updatedRole.ReadOnly)
	resp.Diagnostics.Append(r.setRoleID(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 5. Save
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete deletes a role
func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// 1. Read the state to get the role name
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Call the API to delete
	err := r.client.DeleteRole(ctx, state.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting role",
			fmt.Sprintf("Could not delete role %s: %s", state.Name.ValueString(), err),
		)
		return
	}

	// The state is automatically cleared after Delete
}

// ImportState allows importing an existing role via `terraform import`
func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

// descriptionValue returns the description value, or an empty string if null
func descriptionValue(d types.String) string {
	if d.IsNull() || d.IsUnknown() {
		return ""
	}
	return d.ValueString()
}

// permissionsValidator validates that permissions are not empty
type permissionsValidator struct{}

func (v permissionsValidator) Description(ctx context.Context) string {
	return "Validates that permissions don't contain empty strings"
}

func (v permissionsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v permissionsValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var perms []types.String
	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(ctx, &perms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	for _, p := range perms {
		// An element unknown at plan time (e.g.
		// "streams:read:${graylog_stream.x.id}" before the stream exists)
		// reads as "" through ValueString: it must not be mistaken for an
		// empty permission. Validation runs again once it is known.
		if p.IsUnknown() {
			continue
		}
		if p.ValueString() == "" {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Empty permission",
				"Permissions cannot contain empty strings",
			)
			return
		}
	}
}

// setRoleID looks up model's role ID by name (see the "id" attribute).
func (r *roleResource) setRoleID(ctx context.Context, model *roleResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	id, err := r.client.GetRoleID(ctx, model.Name.ValueString())
	if err != nil {
		diags.AddError("Error reading role ID", fmt.Sprintf("Could not look up the ID of role %s: %s", model.Name.ValueString(), err))
		return diags
	}
	if id == "" {
		diags.AddError("Error reading role ID", fmt.Sprintf("Role %s is not listed by /authz/roles", model.Name.ValueString()))
		return diags
	}
	model.ID = types.StringValue(id)
	return diags
}
