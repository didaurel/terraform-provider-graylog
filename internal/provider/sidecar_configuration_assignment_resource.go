// sidecar_configuration_assignment_resource.go - Terraform resource
// assigning a sidecar configuration to one sidecar
//
// Graylog only offers to replace a sidecar's manual assignments as a
// whole (its tag-based ones stay), so each resource reads them, adds or
// removes its own, and writes them back: assignments made in the web
// interface survive. A per-sidecar lock keeps resources on the same
// sidecar in one apply from overwriting each other.
package provider

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                = &sidecarConfigurationAssignmentResource{}
	_ resource.ResourceWithConfigure   = &sidecarConfigurationAssignmentResource{}
	_ resource.ResourceWithImportState = &sidecarConfigurationAssignmentResource{}
)

// sidecarLocks holds one *sync.Mutex per node ID.
var sidecarLocks sync.Map

func lockSidecar(nodeID string) func() {
	m, _ := sidecarLocks.LoadOrStore(nodeID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

type sidecarConfigurationAssignmentResource struct {
	client *client.GraylogClient
}

type sidecarConfigurationAssignmentModel struct {
	ID               types.String `tfsdk:"id"`
	NodeID           types.String `tfsdk:"node_id"`
	ConfigurationID  types.String `tfsdk:"configuration_id"`
	CollectorID      types.String `tfsdk:"collector_id"`
	AssignedFromTags types.Set    `tfsdk:"assigned_from_tags"`
}

func NewSidecarConfigurationAssignmentResource() resource.Resource {
	return &sidecarConfigurationAssignmentResource{}
}

func (r *sidecarConfigurationAssignmentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sidecar_configuration_assignment"
}

func (r *sidecarConfigurationAssignmentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Assigns a sidecar configuration to one sidecar, in addition to the sidecars graylog_sidecar_configuration's tags select. " +
			"The sidecar must have registered with Graylog: Graylog can't assign to a node ID it doesn't know yet. " +
			"Other manual assignments of the sidecar, such as ones made in the web interface, are left as they are. " +
			"If the configuration is also assigned through tags, destroying this resource doesn't remove that assignment. " +
			"Graylog only replaces a sidecar's manual assignments as a whole: the provider serializes the changes to one sidecar within a run, " +
			"but two runs changing the same sidecar at the same time (e.g. from two workspaces) can overwrite each other's assignments. " +
			"Imported with <node_id>/<configuration_id>.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "<node_id>/<configuration_id>.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"node_id": schema.StringAttribute{
				Description:   "Node ID of the sidecar, e.g. data.graylog_sidecar's node_id.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"configuration_id": schema.StringAttribute{
				Description:   "ID of the configuration to assign, e.g. graylog_sidecar_configuration's id.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"collector_id": schema.StringAttribute{
				Description:   "The configuration's collector.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"assigned_from_tags": schema.SetAttribute{
				Description:   "The sidecar tags that also assign the configuration; empty if only this resource does.",
				ElementType:   types.StringType,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *sidecarConfigurationAssignmentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// sidecarNotRegistered explains a node ID Graylog doesn't know.
func sidecarNotRegistered(nodeID string) string {
	return fmt.Sprintf("No sidecar with node ID %s has registered with Graylog. A sidecar registers when it first connects; Graylog can't assign a configuration before that. "+
		"The node ID is in the sidecar's node-id file, or on System > Sidecars.", nodeID)
}

func findAssignment(sidecar *client.Sidecar, configurationID string) *client.SidecarAssignment {
	for i := range sidecar.Assignments {
		if sidecar.Assignments[i].ConfigurationID == configurationID {
			return &sidecar.Assignments[i]
		}
	}
	return nil
}

func manualAssignments(sidecar *client.Sidecar) []client.SidecarAssignment {
	var manual []client.SidecarAssignment
	for _, a := range sidecar.Assignments {
		if a.Manual() {
			manual = append(manual, a)
		}
	}
	return manual
}

func setAssignmentState(model *sidecarConfigurationAssignmentModel, assignment *client.SidecarAssignment) {
	model.ID = types.StringValue(model.NodeID.ValueString() + "/" + model.ConfigurationID.ValueString())
	model.CollectorID = types.StringValue(assignment.CollectorID)
	tags := assignment.AssignedFromTags
	if tags == nil {
		tags = []string{}
	}
	model.AssignedFromTags, _ = types.SetValueFrom(context.Background(), types.StringType, tags)
}

func (r *sidecarConfigurationAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sidecarConfigurationAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nodeID, configurationID := plan.NodeID.ValueString(), plan.ConfigurationID.ValueString()
	configuration, err := r.client.GetSidecarConfiguration(ctx, configurationID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar configuration", fmt.Sprintf("Could not read sidecar configuration %s: %s", configurationID, err))
		return
	}
	if configuration == nil {
		resp.Diagnostics.AddAttributeError(path.Root("configuration_id"), "Sidecar configuration not found", fmt.Sprintf("No sidecar configuration %s exists in Graylog.", configurationID))
		return
	}

	unlock := lockSidecar(nodeID)
	defer unlock()
	sidecar, err := r.client.GetSidecar(ctx, nodeID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar", fmt.Sprintf("Could not read sidecar %s: %s", nodeID, err))
		return
	}
	if sidecar == nil {
		resp.Diagnostics.AddAttributeError(path.Root("node_id"), "Sidecar not registered", sidecarNotRegistered(nodeID))
		return
	}
	manual := manualAssignments(sidecar)
	if existing := findAssignment(&client.Sidecar{Assignments: manual}, configurationID); existing == nil {
		manual = append(manual, client.SidecarAssignment{CollectorID: configuration.CollectorID, ConfigurationID: configurationID})
		if err := r.client.SetSidecarManualAssignments(ctx, nodeID, manual); err != nil {
			resp.Diagnostics.AddError("Error assigning sidecar configuration", err.Error())
			return
		}
		if sidecar, err = r.client.GetSidecar(ctx, nodeID); err != nil || sidecar == nil {
			resp.Diagnostics.AddError("Error reading sidecar", fmt.Sprintf("Could not read sidecar %s after the assignment: %v", nodeID, err))
			return
		}
	}
	assignment := findAssignment(sidecar, configurationID)
	if assignment == nil {
		resp.Diagnostics.AddError("Assignment not stored", fmt.Sprintf("Graylog accepted assigning configuration %s to sidecar %s, but doesn't list it.", configurationID, nodeID))
		return
	}
	setAssignmentState(&plan, assignment)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarConfigurationAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sidecarConfigurationAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nodeID := state.NodeID.ValueString()
	sidecar, err := r.client.GetSidecar(ctx, nodeID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar", fmt.Sprintf("Could not read sidecar %s: %s", nodeID, err))
		return
	}
	var assignment *client.SidecarAssignment
	if sidecar != nil {
		assignment = findAssignment(sidecar, state.ConfigurationID.ValueString())
	}
	if assignment == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	setAssignmentState(&state, assignment)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is never called: both arguments require replacement.
func (r *sidecarConfigurationAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sidecarConfigurationAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *sidecarConfigurationAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sidecarConfigurationAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nodeID, configurationID := state.NodeID.ValueString(), state.ConfigurationID.ValueString()
	unlock := lockSidecar(nodeID)
	defer unlock()
	sidecar, err := r.client.GetSidecar(ctx, nodeID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading sidecar", fmt.Sprintf("Could not read sidecar %s: %s", nodeID, err))
		return
	}
	if sidecar == nil {
		return
	}
	manual := manualAssignments(sidecar)
	remaining := make([]client.SidecarAssignment, 0, len(manual))
	for _, a := range manual {
		if a.ConfigurationID != configurationID {
			remaining = append(remaining, a)
		}
	}
	if len(remaining) != len(manual) {
		if err := r.client.SetSidecarManualAssignments(ctx, nodeID, remaining); err != nil {
			resp.Diagnostics.AddError("Error removing sidecar configuration assignment", err.Error())
			return
		}
	}
	if a := findAssignment(sidecar, configurationID); a != nil && !a.Manual() {
		resp.Diagnostics.AddWarning("Configuration still assigned through tags",
			fmt.Sprintf("Sidecar %s's tags (%s) also select configuration %s, so it stays assigned: change the configuration's or the sidecar's tags to remove it.",
				nodeID, strings.Join(a.AssignedFromTags, ", "), configurationID))
	}
}

func (r *sidecarConfigurationAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	nodeID, configurationID, ok := strings.Cut(req.ID, "/")
	if !ok || nodeID == "" || configurationID == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <node_id>/<configuration_id>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("node_id"), nodeID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("configuration_id"), configurationID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
