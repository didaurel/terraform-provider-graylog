// sidecar_configuration_variable_resource.go - Terraform resource for
// Graylog sidecar configuration variables
//
// Templates use a variable as ${user.<name>}; the computed "reference"
// attribute holds that string. Interpolating it into a configuration's
// template, rather than writing $${user.<name>} by hand, lets Terraform
// order the two: Graylog refuses to delete a variable a template still
// uses, so the configuration must go first.
package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &sidecarConfigurationVariableResource{}
	_ resource.ResourceWithConfigure   = &sidecarConfigurationVariableResource{}
	_ resource.ResourceWithImportState = &sidecarConfigurationVariableResource{}
)

// sidecarVariableNameRegexp is Graylog's rule for variable names: letters,
// digits and '_', not starting with a digit.
var sidecarVariableNameRegexp = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type sidecarConfigurationVariableResource struct {
	client *client.GraylogClient
}

type sidecarConfigurationVariableModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Content     types.String `tfsdk:"content"`
	Reference   types.String `tfsdk:"reference"`
}

func NewSidecarConfigurationVariableResource() resource.Resource {
	return &sidecarConfigurationVariableResource{}
}

func (r *sidecarConfigurationVariableResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sidecar_configuration_variable"
}

func (r *sidecarConfigurationVariableResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog sidecar configuration variable: a named value sidecar configuration templates use as `${user.<name>}`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Server-assigned variable ID (used for import)",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Variable name: letters, digits and '_', not starting with a digit. Unique. Renaming it makes Graylog rewrite the references in every configuration template.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(sidecarVariableNameRegexp, "can only contain A-Z, a-z, 0-9 and '_', and can't start with a digit"),
				},
			},
			"description": schema.StringAttribute{
				Description: "Description of the variable. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"content": schema.StringAttribute{
				Description: "Value the variable stands for in templates",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"reference": schema.StringAttribute{
				Description:   "The variable as templates use it, `${user.<name>}`. Interpolate it into graylog_sidecar_configuration's template so Terraform destroys the configuration before the variable.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{variableReferenceModifier{}},
			},
		},
	}
}

// variableReference is how templates refer to variable name.
func variableReference(name string) string {
	return "${user." + name + "}"
}

// variableReferenceModifier plans reference from the planned name, so it's
// known at plan time and only changes with the name.
type variableReferenceModifier struct{}

func (variableReferenceModifier) Description(context.Context) string {
	return "Set to ${user.<name>} from the planned name."
}

func (m variableReferenceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (variableReferenceModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var name types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("name"), &name)...)
	if name.IsUnknown() || name.IsNull() {
		resp.PlanValue = types.StringUnknown()
		return
	}
	resp.PlanValue = types.StringValue(variableReference(name.ValueString()))
}

func (r *sidecarConfigurationVariableResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func sidecarVariableFromPlan(plan sidecarConfigurationVariableModel) *client.SidecarConfigurationVariable {
	return &client.SidecarConfigurationVariable{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueString(),
		Content:     plan.Content.ValueString(),
	}
}

func mapSidecarVariableToState(variable *client.SidecarConfigurationVariable, model *sidecarConfigurationVariableModel) {
	model.ID = types.StringValue(variable.ID)
	model.Name = types.StringValue(variable.Name)
	model.Description = types.StringValue(variable.Description)
	model.Content = types.StringValue(variable.Content)
	model.Reference = types.StringValue(variableReference(variable.Name))
}

func (r *sidecarConfigurationVariableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sidecarConfigurationVariableModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreateSidecarConfigurationVariable(ctx, sidecarVariableFromPlan(plan))
	if err != nil {
		resp.Diagnostics.AddError("Error creating sidecar configuration variable",
			fmt.Sprintf("Could not create sidecar configuration variable %s: %s", plan.Name.ValueString(), err))
		return
	}
	mapSidecarVariableToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarConfigurationVariableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sidecarConfigurationVariableModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	variable, err := r.client.GetSidecarConfigurationVariable(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar configuration variable",
			fmt.Sprintf("Could not read sidecar configuration variable %s: %s", state.ID.ValueString(), err))
		return
	}
	if variable == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	mapSidecarVariableToState(variable, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *sidecarConfigurationVariableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state sidecarConfigurationVariableModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.client.UpdateSidecarConfigurationVariable(ctx, state.ID.ValueString(), sidecarVariableFromPlan(plan))
	if err != nil {
		resp.Diagnostics.AddError("Error updating sidecar configuration variable",
			fmt.Sprintf("Could not update sidecar configuration variable %s: %s", state.ID.ValueString(), err))
		return
	}
	mapSidecarVariableToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarConfigurationVariableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sidecarConfigurationVariableModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSidecarConfigurationVariable(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting sidecar configuration variable",
			fmt.Sprintf("Could not delete sidecar configuration variable %s: %s%s", state.ID.ValueString(), err, sidecarVariableDeleteHint(err, state.Name.ValueString())))
	}
}

// sidecarVariableDeleteHint explains Graylog's 400 for a variable still
// used by a template ("Variable is still used in the following
// configurations: ...", ConfigurationVariableResource, 7.x).
func sidecarVariableDeleteHint(err error, name string) string {
	if !strings.Contains(err.Error(), "Variable is still used in the following configurations") {
		return ""
	}
	return fmt.Sprintf("\n\nRemove %s from those templates first. For a configuration managed by Terraform, interpolate this resource's reference attribute into its template instead of writing $${user.%s}: Terraform then destroys the configuration before the variable.", variableReference(name), name)
}

func (r *sidecarConfigurationVariableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
