// sidecar_collector_resource.go - Terraform resource for Graylog sidecar
// collectors
//
// For custom collectors. Graylog ships the usual ones (filebeat,
// winlogbeat, nxlog...); reference those with the graylog_sidecar_collector
// data source rather than redefining them.
package provider

import (
	"context"
	"fmt"
	"regexp"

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
	_ resource.Resource                   = &sidecarCollectorResource{}
	_ resource.ResourceWithConfigure      = &sidecarCollectorResource{}
	_ resource.ResourceWithImportState    = &sidecarCollectorResource{}
	_ resource.ResourceWithValidateConfig = &sidecarCollectorResource{}
)

// sidecarOperatingSystems are the node_operating_system values Graylog
// accepts (CollectorResource.VALID_OPERATING_SYSTEMS, 7.x).
var sidecarOperatingSystems = []string{"linux", "windows", "darwin", "freebsd"}

// sidecarCollectorNameRegexp is Graylog's rule for collector names.
var sidecarCollectorNameRegexp = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type sidecarCollectorResource struct {
	client *client.GraylogClient
}

type sidecarCollectorModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	NodeOperatingSystem  types.String `tfsdk:"node_operating_system"`
	ServiceType          types.String `tfsdk:"service_type"`
	ExecutablePath       types.String `tfsdk:"executable_path"`
	ExecuteParameters    types.String `tfsdk:"execute_parameters"`
	ValidationParameters types.String `tfsdk:"validation_parameters"`
	DefaultTemplate      types.String `tfsdk:"default_template"`
}

func NewSidecarCollectorResource() resource.Resource {
	return &sidecarCollectorResource{}
}

func (r *sidecarCollectorResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sidecar_collector"
}

func (r *sidecarCollectorResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	// Optional strings Graylog stores as given and may return null for:
	// default "" so an unset one plans as what Read stores (null -> "").
	optionalString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Description: description + " Defaults to \"\".",
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(""),
		}
	}
	resp.Schema = schema.Schema{
		Description: "Manages a custom Graylog sidecar collector: a log shipper the Graylog Sidecar can run. For the collectors Graylog ships (filebeat, winlogbeat, nxlog...), use the graylog_sidecar_collector data source instead.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Server-assigned collector ID (used for import)",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description: "Collector name: letters, digits, '_', '-' and '.'. Unique per operating system.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(sidecarCollectorNameRegexp, "can only contain A-Z, a-z, 0-9, '_', '-' and '.'"),
				},
			},
			"node_operating_system": schema.StringAttribute{
				Description: "Operating system the collector runs on: one of " + quotedList(sidecarOperatingSystems) + ".",
				Required:    true,
				Validators:  []validator.String{stringvalidator.OneOf(sidecarOperatingSystems...)},
			},
			"service_type": schema.StringAttribute{
				Description: "How the sidecar runs the collector: `exec` (a foreground process, the default) or `svc` (a Windows service, only with node_operating_system = \"windows\").",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("exec"),
				Validators:  []validator.String{stringvalidator.OneOf("exec", "svc")},
			},
			"executable_path": schema.StringAttribute{
				Description: "Path of the collector binary on the sidecar's host",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"execute_parameters":    optionalString("Command line parameters; %s is replaced by the path of the configuration file the sidecar renders."),
			"validation_parameters": optionalString("Command line parameters the sidecar uses to check a configuration before running the collector with it; %s is replaced by its path."),
			"default_template":      optionalString("Configuration template new configurations for this collector start from in the web interface."),
		},
	}
}

// ValidateConfig rejects service_type "svc" outside Windows, as Graylog does.
func (r *sidecarCollectorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config sidecarCollectorModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.ServiceType.ValueString() == "svc" && !config.NodeOperatingSystem.IsUnknown() && config.NodeOperatingSystem.ValueString() != "windows" {
		resp.Diagnostics.AddAttributeError(path.Root("service_type"), "Invalid service type",
			fmt.Sprintf("service_type \"svc\" (Windows service) only works with node_operating_system = \"windows\", not %q.", config.NodeOperatingSystem.ValueString()))
	}
}

func (r *sidecarCollectorResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func sidecarCollectorFromPlan(plan sidecarCollectorModel) *client.SidecarCollector {
	return &client.SidecarCollector{
		Name:                 plan.Name.ValueString(),
		NodeOperatingSystem:  plan.NodeOperatingSystem.ValueString(),
		ServiceType:          plan.ServiceType.ValueString(),
		ExecutablePath:       plan.ExecutablePath.ValueString(),
		ExecuteParameters:    plan.ExecuteParameters.ValueString(),
		ValidationParameters: plan.ValidationParameters.ValueString(),
		DefaultTemplate:      plan.DefaultTemplate.ValueString(),
	}
}

// mapSidecarCollectorToState maps a collector to the model; Graylog's
// nulls (decoded as "") become "".
func mapSidecarCollectorToState(collector *client.SidecarCollector, model *sidecarCollectorModel) {
	model.ID = types.StringValue(collector.ID)
	model.Name = types.StringValue(collector.Name)
	model.NodeOperatingSystem = types.StringValue(collector.NodeOperatingSystem)
	model.ServiceType = types.StringValue(collector.ServiceType)
	model.ExecutablePath = types.StringValue(collector.ExecutablePath)
	model.ExecuteParameters = types.StringValue(collector.ExecuteParameters)
	model.ValidationParameters = types.StringValue(collector.ValidationParameters)
	model.DefaultTemplate = types.StringValue(collector.DefaultTemplate)
}

func (r *sidecarCollectorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sidecarCollectorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreateSidecarCollector(ctx, sidecarCollectorFromPlan(plan))
	if err != nil {
		resp.Diagnostics.AddError("Error creating sidecar collector",
			fmt.Sprintf("Could not create sidecar collector %s (%s): %s", plan.Name.ValueString(), plan.NodeOperatingSystem.ValueString(), err))
		return
	}
	mapSidecarCollectorToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarCollectorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sidecarCollectorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	collector, err := r.client.GetSidecarCollector(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar collector",
			fmt.Sprintf("Could not read sidecar collector %s: %s", state.ID.ValueString(), err))
		return
	}
	if collector == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	mapSidecarCollectorToState(collector, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *sidecarCollectorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state sidecarCollectorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.client.UpdateSidecarCollector(ctx, state.ID.ValueString(), sidecarCollectorFromPlan(plan))
	if err != nil {
		resp.Diagnostics.AddError("Error updating sidecar collector",
			fmt.Sprintf("Could not update sidecar collector %s: %s", state.ID.ValueString(), err))
		return
	}
	mapSidecarCollectorToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarCollectorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sidecarCollectorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSidecarCollector(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting sidecar collector",
			fmt.Sprintf("Could not delete sidecar collector %s: %s", state.ID.ValueString(), err))
	}
}

func (r *sidecarCollectorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
