// message_processors_resource.go - Terraform resource managing the order
// and enablement of Graylog's message processors
//
// A cluster-wide singleton. Graylog silently fixes an order that leaves
// out or misspells processors, which would show as a permanent diff, so
// the order is checked against the installed processors before writing.
// Destroying the resource leaves Graylog's configuration as is: there's no
// meaningful default to go back to.
package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// messageProcessorsSingletonID is the resource's fixed ID (and import ID).
const messageProcessorsSingletonID = "default"

var (
	_ resource.Resource                = &messageProcessorsResource{}
	_ resource.ResourceWithConfigure   = &messageProcessorsResource{}
	_ resource.ResourceWithImportState = &messageProcessorsResource{}
)

type messageProcessorsResource struct {
	client *client.GraylogClient
}

type messageProcessorsResourceModel struct {
	ID                  types.String `tfsdk:"id"`
	ProcessorOrder      types.List   `tfsdk:"processor_order"`
	DisabledProcessors  types.Set    `tfsdk:"disabled_processors"`
	AvailableProcessors types.Map    `tfsdk:"available_processors"`
}

func NewMessageProcessorsResource() resource.Resource {
	return &messageProcessorsResource{}
}

func (r *messageProcessorsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_message_processors"
}

func (r *messageProcessorsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the order in which Graylog's message processors run and which are disabled " +
			"(System > Configurations > Message Processors). There is one configuration per cluster: declare this resource once. " +
			"Processors are identified by class name; available_processors maps the names the web interface shows to class names. " +
			"Destroying the resource leaves Graylog's configuration as is.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Always \"default\" (also the import ID).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"processor_order": schema.ListAttribute{
				Description: "Class names of the message processors, in the order they run. It must list every installed processor exactly once " +
					"(see available_processors); this is checked before writing. Unset keeps Graylog's current order.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				Validators:    []validator.List{listvalidator.SizeAtLeast(1), listvalidator.UniqueValues()},
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"disabled_processors": schema.SetAttribute{
				Description: "Class names of the message processors that don't run. Defaults to none.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
			},
			"available_processors": schema.MapAttribute{
				Description:   "The installed message processors: name, as the web interface shows it, to class name.",
				ElementType:   types.StringType,
				Computed:      true,
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *messageProcessorsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *messageProcessorsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.write(ctx, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *messageProcessorsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.write(ctx, req.Plan, &resp.State, &resp.Diagnostics)
}

// write checks the planned configuration against the installed
// processors, stores it and saves what Graylog stored.
func (r *messageProcessorsResource) write(ctx context.Context, planned tfsdk.Plan, state *tfsdk.State, diags *diag.Diagnostics) {
	var plan messageProcessorsResourceModel
	diags.Append(planned.Get(ctx, &plan)...)
	if diags.HasError() {
		return
	}
	current, err := r.client.GetMessageProcessorsConfig(ctx)
	if err != nil {
		diags.AddError("Error reading the message processors configuration", err.Error())
		return
	}
	var order, disabled []string
	if plan.ProcessorOrder.IsNull() || plan.ProcessorOrder.IsUnknown() {
		order = current.ClassNames()
	} else {
		diags.Append(plan.ProcessorOrder.ElementsAs(ctx, &order, false)...)
	}
	diags.Append(plan.DisabledProcessors.ElementsAs(ctx, &disabled, false)...)
	if diags.HasError() {
		return
	}
	config, err := messageProcessorsConfigFor(current.ProcessorOrder, order, disabled)
	if err != nil {
		diags.AddError("Invalid message processors configuration", err.Error())
		return
	}
	stored, err := r.client.UpdateMessageProcessorsConfig(ctx, config)
	if err != nil {
		diags.AddError("Error updating the message processors configuration", err.Error())
		return
	}
	diags.Append(state.Set(ctx, messageProcessorsToState(stored))...)
}

// messageProcessorsConfigFor builds the configuration to store, or
// explains why order and disabled don't match the installed processors.
func messageProcessorsConfigFor(installed []client.MessageProcessorDescriptor, order, disabled []string) (*client.MessageProcessorsConfig, error) {
	byClass := make(map[string]client.MessageProcessorDescriptor, len(installed))
	for _, p := range installed {
		byClass[p.ClassName] = p
	}
	var problems []string
	config := &client.MessageProcessorsConfig{DisabledProcessors: disabled}
	var unknown []string
	for _, class := range order {
		p, ok := byClass[class]
		if !ok {
			unknown = append(unknown, class)
			continue
		}
		config.ProcessorOrder = append(config.ProcessorOrder, p)
	}
	if len(unknown) > 0 {
		problems = append(problems, "processor_order lists processors that aren't installed: "+quotedList(unknown))
	}
	var missing []string
	for _, p := range installed {
		if !slices.Contains(order, p.ClassName) {
			missing = append(missing, p.ClassName)
		}
	}
	if len(missing) > 0 {
		problems = append(problems, "processor_order must list every installed processor; it leaves out "+quotedList(missing)+
			" (Graylog would append them at the end)")
	}
	unknown = nil
	for _, class := range disabled {
		if _, ok := byClass[class]; !ok {
			unknown = append(unknown, class)
		}
	}
	if len(unknown) > 0 {
		problems = append(problems, "disabled_processors lists processors that aren't installed: "+quotedList(unknown))
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("%s.\n\nInstalled processors (name: class name):\n%s", strings.Join(problems, ".\n"), describeProcessors(installed))
	}
	return config, nil
}

func describeProcessors(processors []client.MessageProcessorDescriptor) string {
	lines := make([]string, len(processors))
	for i, p := range processors {
		lines[i] = fmt.Sprintf("  %s: %s", p.Name, p.ClassName)
	}
	return strings.Join(lines, "\n")
}

func messageProcessorsToState(config *client.MessageProcessorsConfig) messageProcessorsResourceModel {
	order := make([]attr.Value, len(config.ProcessorOrder))
	available := make(map[string]attr.Value, len(config.ProcessorOrder))
	for i, p := range config.ProcessorOrder {
		order[i] = types.StringValue(p.ClassName)
		available[p.Name] = types.StringValue(p.ClassName)
	}
	disabled := make([]attr.Value, len(config.DisabledProcessors))
	for i, class := range config.DisabledProcessors {
		disabled[i] = types.StringValue(class)
	}
	return messageProcessorsResourceModel{
		ID:                  types.StringValue(messageProcessorsSingletonID),
		ProcessorOrder:      types.ListValueMust(types.StringType, order),
		DisabledProcessors:  types.SetValueMust(types.StringType, disabled),
		AvailableProcessors: types.MapValueMust(types.StringType, available),
	}
}

func (r *messageProcessorsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	config, err := r.client.GetMessageProcessorsConfig(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the message processors configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, messageProcessorsToState(config))...)
}

// Delete only forgets the configuration: Graylog keeps it.
func (r *messageProcessorsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}

// ImportState takes "default" (any ID works: there's one configuration).
func (r *messageProcessorsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), messageProcessorsSingletonID)...)
}
