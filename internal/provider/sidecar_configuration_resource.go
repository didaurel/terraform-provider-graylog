// sidecar_configuration_resource.go - Terraform resource for Graylog
// sidecar configurations
//
// A configuration is the template of one collector's configuration file.
// Sidecars whose own tags (in their sidecar.yml) match one of its tags get
// it assigned automatically; graylog_sidecar_configuration_assignment
// assigns one to an individual sidecar.
package provider

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &sidecarConfigurationResource{}
	_ resource.ResourceWithConfigure   = &sidecarConfigurationResource{}
	_ resource.ResourceWithImportState = &sidecarConfigurationResource{}
)

// sidecarColorRegexp: the web interface's color picker stores #rrggbb.
var sidecarColorRegexp = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// sidecarConfigurationNameRegexp is Graylog's rule for configuration
// names: not empty, none of ; * ? " < > | &.
var sidecarConfigurationNameRegexp = regexp.MustCompile(`^[^;*?"<>|&]+$`)

type sidecarConfigurationResource struct {
	client *client.GraylogClient
}

type sidecarConfigurationModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	CollectorID types.String `tfsdk:"collector_id"`
	Color       types.String `tfsdk:"color"`
	Template    types.String `tfsdk:"template"`
	Tags        types.Set    `tfsdk:"tags"`
}

func NewSidecarConfigurationResource() resource.Resource {
	return &sidecarConfigurationResource{}
}

func (r *sidecarConfigurationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sidecar_configuration"
}

func (r *sidecarConfigurationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog sidecar configuration: the template of a collector's configuration file. Sidecars whose tags match one of its tags get it automatically; graylog_sidecar_configuration_assignment assigns it to an individual sidecar.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Server-assigned configuration ID (used for import)",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Configuration name. Unique; can't contain ; * ? \" < > | &.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(sidecarConfigurationNameRegexp, `can't be empty or contain ; * ? " < > | &`),
				},
			},
			"collector_id": schema.StringAttribute{
				Description: "ID of the collector this configuration is for, e.g. data.graylog_sidecar_collector.filebeat.id. Graylog refuses to change it while a sidecar uses the configuration.",
				Required:    true,
			},
			"color": schema.StringAttribute{
				Description: "Color the web interface shows the configuration with, as #rrggbb. Defaults to \"#ffffff\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("#ffffff"),
				Validators:  []validator.String{stringvalidator.RegexMatches(sidecarColorRegexp, "must be a #rrggbb color")},
			},
			"template": schema.StringAttribute{
				Description: "Configuration file template, rendered by Graylog for each sidecar. Graylog's own variables are written `${sidecar.nodeName}`, which needs escaping as `$${sidecar.nodeName}` in HCL; for configuration variables, interpolate graylog_sidecar_configuration_variable's reference. " +
					"The template is stored in the state in clear: keep secrets out of it, in a variable set with content_wo.",
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"tags": schema.SetAttribute{
				Description: "Sidecars with one of these tags in their own configuration get this configuration assigned automatically. Defaults to none.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, nil)),
			},
		},
	}
}

func (r *sidecarConfigurationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func sidecarConfigurationFromPlan(ctx context.Context, plan sidecarConfigurationModel) (*client.SidecarConfiguration, error) {
	tags := []string{}
	if diags := plan.Tags.ElementsAs(ctx, &tags, false); diags.HasError() {
		return nil, fmt.Errorf("reading tags: %v", diags)
	}
	sort.Strings(tags)
	return &client.SidecarConfiguration{
		Name:        plan.Name.ValueString(),
		CollectorID: plan.CollectorID.ValueString(),
		Color:       plan.Color.ValueString(),
		Template:    plan.Template.ValueString(),
		Tags:        tags,
	}, nil
}

func mapSidecarConfigurationToState(configuration *client.SidecarConfiguration, model *sidecarConfigurationModel) {
	model.ID = types.StringValue(configuration.ID)
	model.Name = types.StringValue(configuration.Name)
	model.CollectorID = types.StringValue(configuration.CollectorID)
	model.Color = types.StringValue(configuration.Color)
	model.Template = types.StringValue(configuration.Template)
	tags := make([]attr.Value, len(configuration.Tags))
	for i, tag := range configuration.Tags {
		tags[i] = types.StringValue(tag)
	}
	model.Tags = types.SetValueMust(types.StringType, tags)
}

func (r *sidecarConfigurationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sidecarConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	configuration, err := sidecarConfigurationFromPlan(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid sidecar configuration", err.Error())
		return
	}
	created, err := r.client.CreateSidecarConfiguration(ctx, configuration)
	if err != nil {
		resp.Diagnostics.AddError("Error creating sidecar configuration",
			fmt.Sprintf("Could not create sidecar configuration %s: %s", plan.Name.ValueString(), err))
		return
	}
	mapSidecarConfigurationToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarConfigurationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sidecarConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	configuration, err := r.client.GetSidecarConfiguration(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar configuration",
			fmt.Sprintf("Could not read sidecar configuration %s: %s", state.ID.ValueString(), err))
		return
	}
	if configuration == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	mapSidecarConfigurationToState(configuration, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *sidecarConfigurationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state sidecarConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	configuration, err := sidecarConfigurationFromPlan(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid sidecar configuration", err.Error())
		return
	}
	updated, err := r.client.UpdateSidecarConfiguration(ctx, state.ID.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError("Error updating sidecar configuration",
			fmt.Sprintf("Could not update sidecar configuration %s: %s", state.ID.ValueString(), err))
		return
	}
	mapSidecarConfigurationToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarConfigurationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sidecarConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSidecarConfiguration(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting sidecar configuration",
			fmt.Sprintf("Could not delete sidecar configuration %s: %s%s", state.ID.ValueString(), err, sidecarConfigurationDeleteHint(err)))
	}
}

// sidecarConfigurationDeleteHint explains Graylog's 400 for a
// configuration still assigned to a sidecar ("Configuration still in use,
// cannot delete.", ConfigurationResource, 7.x).
func sidecarConfigurationDeleteHint(err error) string {
	if !strings.Contains(err.Error(), "Configuration still in use") {
		return ""
	}
	return "\n\nA sidecar still has this configuration assigned. Unassign it first: remove the matching tag from the sidecar's own configuration, or unassign it under System > Sidecars in the web interface. For an assignment managed by graylog_sidecar_configuration_assignment, reference this configuration's id in it: Terraform then removes the assignment before the configuration."
}

func (r *sidecarConfigurationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
