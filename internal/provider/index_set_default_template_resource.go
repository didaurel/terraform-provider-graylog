// index_set_default_template_resource.go - Terraform resource choosing the
// cluster's default index set template
//
// A cluster-wide singleton: Graylog always has a default template and
// can't be left without one. Create remembers the default it replaces
// (previous_template_id) and Delete puts it back, so destroying a
// configuration that also manages the template works: Graylog refuses to
// delete the template that is the default.
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// defaultTemplateSingletonID is the resource's fixed ID (and import ID):
// there's one default template per cluster.
const defaultTemplateSingletonID = "default"

var (
	_ resource.Resource                = &indexSetDefaultTemplateResource{}
	_ resource.ResourceWithConfigure   = &indexSetDefaultTemplateResource{}
	_ resource.ResourceWithImportState = &indexSetDefaultTemplateResource{}
)

type indexSetDefaultTemplateResource struct {
	client *client.GraylogClient
}

type indexSetDefaultTemplateResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	TemplateID         types.String `tfsdk:"template_id"`
	PreviousTemplateID types.String `tfsdk:"previous_template_id"`
}

func NewIndexSetDefaultTemplateResource() resource.Resource {
	return &indexSetDefaultTemplateResource{}
}

func (r *indexSetDefaultTemplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_index_set_default_template"
}

func (r *indexSetDefaultTemplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Chooses the cluster's default index set template, the one the web interface pre-selects when creating an index set. " +
			"There is one per cluster: declare this resource once. Built-in templates can't be the default. " +
			"Destroying it makes the template that was the default before it was created the default again, if it still exists; otherwise the current default stays.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Always \"default\" (also the import ID).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"template_id": schema.StringAttribute{
				Description: "ID of the index set template to make the default, e.g. graylog_index_set_template.example.id.",
				Required:    true,
			},
			"previous_template_id": schema.StringAttribute{
				Description:   "ID of the template that was the default when this resource was created, restored on destroy. Null after an import.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *indexSetDefaultTemplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *indexSetDefaultTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan indexSetDefaultTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	previous, err := r.client.GetDefaultIndexSetTemplateID(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the default index set template", err.Error())
		return
	}
	if !r.setDefault(ctx, plan.TemplateID.ValueString(), &resp.Diagnostics) {
		return
	}
	plan.ID = types.StringValue(defaultTemplateSingletonID)
	plan.PreviousTemplateID = stringOrNull(previous)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *indexSetDefaultTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state indexSetDefaultTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.client.GetDefaultIndexSetTemplateID(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the default index set template", err.Error())
		return
	}
	if current == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(defaultTemplateSingletonID)
	state.TemplateID = types.StringValue(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *indexSetDefaultTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state indexSetDefaultTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.setDefault(ctx, plan.TemplateID.ValueString(), &resp.Diagnostics) {
		return
	}
	plan.ID = types.StringValue(defaultTemplateSingletonID)
	plan.PreviousTemplateID = state.PreviousTemplateID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete restores previous_template_id as the default, if there is one,
// it differs from the current default and it still exists.
func (r *indexSetDefaultTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state indexSetDefaultTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	previous := state.PreviousTemplateID.ValueString()
	current := state.TemplateID.ValueString()
	keep := fmt.Sprintf("Index set template %s stays the cluster's default: Graylog can't be left without one.", current)
	switch previous {
	case "":
		resp.Diagnostics.AddWarning("Default index set template left as is",
			keep+" No previous default was recorded (the resource was imported, or there was none).")
		return
	case current:
		return
	}
	template, err := r.client.GetIndexSetTemplate(ctx, previous)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the previous default index set template", err.Error())
		return
	}
	if template == nil {
		resp.Diagnostics.AddWarning("Default index set template left as is",
			keep+fmt.Sprintf(" The previous default, %s, no longer exists.", previous))
		return
	}
	r.setDefault(ctx, previous, &resp.Diagnostics)
}

func (r *indexSetDefaultTemplateResource) setDefault(ctx context.Context, templateID string, diags *diag.Diagnostics) bool {
	if err := r.client.SetDefaultIndexSetTemplate(ctx, templateID); err != nil {
		diags.AddError("Error setting the default index set template",
			fmt.Sprintf("Could not make index set template %s the default: %s", templateID, err))
		return false
	}
	return true
}

// ImportState takes "default" (any ID works: there's one default).
func (r *indexSetDefaultTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), defaultTemplateSingletonID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("previous_template_id"), types.StringNull())...)
}
