// event_definition_resource.go - Terraform resource for Graylog event
// definitions (the condition side of alerting — WHEN to raise an event —
// paired with the notifications, graylog_event_notification by ID, to
// fire when it does).
//
// "configuration" is a JSON string, not a native schema, same reasoning as
// graylog_input/graylog_event_notification: its shape is entirely
// different per processor type (aggregation-v1, correlation-v1,
// sigma-v1, ...) — see internal/client/event_definitions.go. Only
// aggregation-v1 has been verified against the real API as of this
// writing (confirmed via GET /events/entity_types that filter-v1, a type
// that would otherwise seem like the obvious first choice, doesn't even
// exist on this Graylog version — processor types must be verified
// empirically, not assumed from older Graylog documentation).
//
// notification_settings is modeled as two flat attributes
// (notification_grace_period_ms/notification_backlog_size) rather than a
// nested object, matching this provider's existing flat-attribute style
// (no nested attributes are used anywhere else in this codebase) for a
// value that's always a fixed two-field shape, never polymorphic.
//
// key_spec (correlation/dedup keys — not needed for aggregation-v1) is
// intentionally not exposed as a user-settable attribute in v1; it's
// always sent as an empty array, same "narrow the scope to what's
// actually needed" call as not exposing storage/field_spec/scheduler.
//
// "notifications" is Required, not Optional+Computed, for a reason
// worth preserving: a List/ListNested attribute's Go model field is a
// native slice ([]structType), and a native slice cannot represent
// Terraform's "Unknown" plan value the way this provider's existing
// Optional+Computed SCALAR attributes safely do with types.String/
// types.Bool/types.Int64 (those ARE the framework's own value types, so
// they carry Unknown natively). An Optional+Computed list attribute left
// unset in config is Unknown during Create's plan (no prior state to
// derive a default from), and binding an Unknown value into a plain Go
// slice via req.Plan.Get fails. The fix that keeps the Go model simple is
// to make the attribute Required instead (always a literal, known value
// straight from config, even if that's just "notifications = []") rather
// than reach for types.List/types.Object plumbing to represent Unknown
// safely. Confirmed empirically that Graylog never pads the notifications
// array with anything the request didn't send (unlike "configuration", see
// below), so a 1:1 Required mapping is also accurate, not just convenient.
//
// Graylog echoes back several "configuration" keys with harmless defaults for
// aggregation-v1 even when a request never set them (confirmed
// empirically, 2026-12-11: a 7-key request came back with 15 keys).
// Mapping every echoed key verbatim into state would create a
// permanent diff against a user's intentionally minimal config, so
// Read/Create/Update filter the response down to filterToReference
// (config_filter.go — shared with graylog_event_notification) before
// writing "configuration" to state — but deliberately NOT down to a fixed,
// restrictive allowlist: see config_filter.go's top comment and
// client.EventDefinitionConfigKeys' doc comment for why (short
// version: an earlier version of this file used a static registry as
// both an allowlist AND a validator, which worked but was needlessly
// restrictive — a user legitimately could not set a real
// aggregation-v1 field this provider's own tests never happened to
// exercise, and a key with a non-null default, like
// use_cron_scheduling, needed its own separate default-tracking map
// just to avoid a false diff for the common case, yet still produced
// one for a user who wrote its default value explicitly). Graylog
// itself already rejects a genuinely unknown config key with a loud
// 400 (confirmed empirically for aggregation-v1 too, 2026-12-13), so
// this provider doesn't need to validate that independently.
//
// An earlier version of this resource also tried the model-based
// approach without a fallback at all. That broke on `terraform
// import`: ImportStatePassthroughID only sets "id" before Read runs,
// so there is no prior config to use as a reference — decoding an
// empty string as JSON errored ("unexpected end of JSON input").
// filterToReference's fallback to client.EventDefinitionConfigKeys
// when there's no reference to read is what fixes that.
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                 = &eventDefinitionResource{}
	_ resource.ResourceWithConfigure    = &eventDefinitionResource{}
	_ resource.ResourceWithImportState  = &eventDefinitionResource{}
	_ resource.ResourceWithUpgradeState = &eventDefinitionResource{}
)

// eventDefinitionResource implements the graylog_event_definition resource
type eventDefinitionResource struct {
	client *client.GraylogClient
}

// eventDefinitionNotificationHandlerModel maps one element of the
// "notifications" list — a reference to a graylog_event_notification by
// ID, with optional per-definition parameters.
type eventDefinitionNotificationHandlerModel struct {
	NotificationID         types.String         `tfsdk:"notification_id"`
	NotificationParameters jsontypes.Normalized `tfsdk:"notification_parameters"`
}

// eventDefinitionResourceModel maps the Terraform schema to Go types.
type eventDefinitionResourceModel struct {
	ID                        types.String                              `tfsdk:"id"`
	Title                     types.String                              `tfsdk:"title"`
	Description               types.String                              `tfsdk:"description"`
	Type                      types.String                              `tfsdk:"type"`
	Priority                  types.Int64                               `tfsdk:"priority"`
	Alert                     types.Bool                                `tfsdk:"alert"`
	Enabled                   types.Bool                                `tfsdk:"enabled"`
	NotificationGracePeriodMs types.Int64                               `tfsdk:"notification_grace_period_ms"`
	NotificationBacklogSize   types.Int64                               `tfsdk:"notification_backlog_size"`
	Notifications             []eventDefinitionNotificationHandlerModel `tfsdk:"notifications"`
	Configuration             jsontypes.Normalized                      `tfsdk:"configuration"`
}

// NewEventDefinitionResource is the constructor called by the provider
func NewEventDefinitionResource() resource.Resource {
	return &eventDefinitionResource{}
}

// Metadata sets the resource type name: "graylog_event_definition"
func (r *eventDefinitionResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_definition"
}

// Schema defines the attributes available in the .tf file.
func (r *eventDefinitionResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 (0.2.0): attribute renames, see UpgradeState.
		Version:     1,
		Description: "Manages a Graylog event definition (the condition side of alerting — WHEN to raise an event, and which graylog_event_notification(s) to fire)",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned event definition ID",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the event definition",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the event definition. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"type": schema.StringAttribute{
				Description: "Processor type (e.g. 'aggregation-v1'). See GET /events/entity_types on your Graylog instance for the full, version-specific list — verify before assuming a type from Graylog's documentation actually exists on your version (filter-v1 was removed in favor of aggregation-v1, for example). Graylog nests this inside the config object on the wire; it's a separate attribute here for the same ergonomic reasons as graylog_event_notification's type.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"configuration": schema.StringAttribute{
				Description: "Processor-type-specific condition configuration, as a JSON object (use jsonencode(...)), excluding 'type' (set via the type attribute above). Keys vary entirely by processor type; check GET /events/entity_types on your Graylog instance. Only aggregation-v1 is verified against a real instance as of this writing: query, streams, group_by, series, conditions, search_within_ms, execute_every_ms, event_limit, use_cron_scheduling, cron_expression, cron_timezone (filters/query_parameters/stream_categories also exist on this type but their sub-shape isn't verified here).",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
			},
			"priority": schema.Int64Attribute{
				Description: "Event priority. Observed valid values in practice: 1 (low) to 3 (high), matching Graylog's UI — not independently range-validated here.",
				Required:    true,
			},
			"alert": schema.BoolAttribute{
				Description: "Whether this event definition represents an alert (vs. a plain, non-alerting event). Defaults to true, the typical case for a definition that fires notifications.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the definition is scheduled to actually run (Graylog's ENABLED/DISABLED state). Defaults to true. Graylog controls this via a query parameter on create/update, not a body field (confirmed empirically); this provider handles that translation.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"notification_grace_period_ms": schema.Int64Attribute{
				Description: "Minimum time (ms) between two notifications for the same event key. Defaults to 0 (no grace period).",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(0),
			},
			"notification_backlog_size": schema.Int64Attribute{
				Description: "Number of messages to include as context in a firing notification. Defaults to 0.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(0),
			},
			"notifications": schema.ListNestedAttribute{
				Description: "Notifications (graylog_event_notification, by ID) to fire when this definition's condition matches. Use [] for none.",
				Required:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"notification_id": schema.StringAttribute{
							Description: "ID of the graylog_event_notification to fire.",
							Required:    true,
						},
						"notification_parameters": schema.StringAttribute{
							Description: "Per-definition override parameters for the notification, as a JSON object (use jsonencode(...)). Defaults to null (no overrides) — confirmed empirically that Graylog leaves this null when omitted.",
							CustomType:  jsontypes.NormalizedType{},
							Optional:    true,
						},
					},
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *eventDefinitionResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create decodes config/notifications and calls the API to create the
// event definition.
func (r *eventDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eventDefinitionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	configMap, err := decodeEventDefinitionConfig(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	configMap["type"] = plan.Type.ValueString()

	notifications, err := notificationHandlersToClient(plan.Notifications)
	if err != nil {
		resp.Diagnostics.AddError("Invalid notifications", err.Error())
		return
	}

	def := client.EventDefinition{
		Title:       plan.Title.ValueString(),
		Description: descriptionValue(plan.Description),
		Priority:    plan.Priority.ValueInt64(),
		Alert:       plan.Alert.ValueBool(),
		KeySpec:     []string{},
		NotificationSettings: client.EventDefinitionNotificationSettings{
			GracePeriodMs: plan.NotificationGracePeriodMs.ValueInt64(),
			BacklogSize:   plan.NotificationBacklogSize.ValueInt64(),
		},
		Notifications: notifications,
		Config:        configMap,
	}

	created, err := r.client.CreateEventDefinition(ctx, def, plan.Enabled.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating event definition",
			fmt.Sprintf("Could not create event definition %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	diags := mapEventDefinitionToState(created, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current event definition from Graylog and updates
// the Terraform state.
func (r *eventDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eventDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	definition, err := r.client.GetEventDefinition(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading event definition",
			fmt.Sprintf("Could not read event definition %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if definition == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := mapEventDefinitionToState(definition, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *eventDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan eventDefinitionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state eventDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	configMap, err := decodeEventDefinitionConfig(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	configMap["type"] = plan.Type.ValueString()

	notifications, err := notificationHandlersToClient(plan.Notifications)
	if err != nil {
		resp.Diagnostics.AddError("Invalid notifications", err.Error())
		return
	}

	def := client.EventDefinition{
		Title:       plan.Title.ValueString(),
		Description: descriptionValue(plan.Description),
		Priority:    plan.Priority.ValueInt64(),
		Alert:       plan.Alert.ValueBool(),
		KeySpec:     []string{},
		NotificationSettings: client.EventDefinitionNotificationSettings{
			GracePeriodMs: plan.NotificationGracePeriodMs.ValueInt64(),
			BacklogSize:   plan.NotificationBacklogSize.ValueInt64(),
		},
		Notifications: notifications,
		Config:        configMap,
	}

	updated, err := r.client.UpdateEventDefinition(ctx, state.ID.ValueString(), def, plan.Enabled.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating event definition",
			fmt.Sprintf("Could not update event definition %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := mapEventDefinitionToState(updated, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the event definition from Graylog
func (r *eventDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eventDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteEventDefinition(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting event definition",
			fmt.Sprintf("Could not delete event definition %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_event_definition.example <id>`
func (r *eventDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// mapEventDefinitionToState maps API response fields to the Terraform
// state model, filtering "configuration" down to filterToReference (see
// config_filter.go, and this file's top comment, for why). model.Configuration
// is read BEFORE being overwritten below, as the reference for that
// filtering: on Create/Update, model is the plan (so the reference is
// whatever the user just applied); on a plain Read, model is the prior
// state (so the reference is whatever was already there); on the first
// Read after `terraform import`, it's null (ImportStatePassthroughID
// only ever sets "id"), which is exactly the case filterToReference's
// fallback exists for.
// eventDefinitionEnabled converts Graylog's state ("ENABLED" or
// "DISABLED") to enabled. Any other value is reported as not enabled, with
// a warning: a state this provider doesn't know would otherwise silently
// read as disabled, and the next apply would try to "enable" it.
func eventDefinitionEnabled(definition *client.EventDefinition) (types.Bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	switch definition.State {
	case "ENABLED":
		return types.BoolValue(true), diags
	case "DISABLED":
	default:
		diags.AddWarning("Unknown Event Definition State",
			fmt.Sprintf("Graylog reports state %q for event definition %s (%q); this provider only knows ENABLED and DISABLED, so it reads it as enabled = false. Please report this with your Graylog version.",
				definition.State, definition.ID, definition.Title))
	}
	return types.BoolValue(false), diags
}

func mapEventDefinitionToState(definition *client.EventDefinition, model *eventDefinitionResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	reference := model.Configuration

	model.ID = types.StringValue(definition.ID)
	model.Title = types.StringValue(definition.Title)
	model.Description = types.StringValue(definition.Description)
	model.Priority = types.Int64Value(definition.Priority)
	model.Alert = types.BoolValue(definition.Alert)
	enabled, stateDiags := eventDefinitionEnabled(definition)
	diags.Append(stateDiags...)
	model.Enabled = enabled
	model.NotificationGracePeriodMs = types.Int64Value(definition.NotificationSettings.GracePeriodMs)
	model.NotificationBacklogSize = types.Int64Value(definition.NotificationSettings.BacklogSize)

	notifications, notifDiags := notificationHandlersToModel(definition.Notifications)
	diags.Append(notifDiags...)
	if diags.HasError() {
		return diags
	}
	model.Notifications = notifications

	processorType, _ := definition.Config["type"].(string)
	model.Type = types.StringValue(processorType)

	filtered := filterToReference(definition.Config, reference, func() (map[string]bool, bool) {
		return client.EventDefinitionConfigKeys(processorType)
	})
	configJSON, err := json.Marshal(filtered)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}

// notificationHandlersToClient decodes each element's notification_parameters.
func notificationHandlersToClient(models []eventDefinitionNotificationHandlerModel) ([]client.EventDefinitionNotificationHandler, error) {
	handlers := make([]client.EventDefinitionNotificationHandler, 0, len(models))
	for _, m := range models {
		handler := client.EventDefinitionNotificationHandler{NotificationID: m.NotificationID.ValueString()}
		if !m.NotificationParameters.IsNull() && m.NotificationParameters.ValueString() != "" {
			params, err := decodeEventDefinitionConfig(m.NotificationParameters.ValueString())
			if err != nil {
				return nil, fmt.Errorf("notification_parameters must be a valid JSON object: %w", err)
			}
			handler.NotificationParameters = params
		}
		handlers = append(handlers, handler)
	}
	return handlers, nil
}

// notificationHandlersToModel is notificationHandlersToClient's inverse.
func notificationHandlersToModel(handlers []client.EventDefinitionNotificationHandler) ([]eventDefinitionNotificationHandlerModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	models := make([]eventDefinitionNotificationHandlerModel, 0, len(handlers))
	for _, h := range handlers {
		m := eventDefinitionNotificationHandlerModel{NotificationID: types.StringValue(h.NotificationID)}
		if h.NotificationParameters == nil {
			m.NotificationParameters = jsontypes.NewNormalizedNull()
		} else {
			b, err := json.Marshal(h.NotificationParameters)
			if err != nil {
				diags.AddError("Error encoding notification_parameters", err.Error())
				return nil, diags
			}
			m.NotificationParameters = jsontypes.NewNormalizedValue(string(b))
		}
		models = append(models, m)
	}
	return models, diags
}

// decodeEventDefinitionConfig parses a
// "configuration"/"notification_parameters" JSON string attribute into the
// map the Graylog API expects.
func decodeEventDefinitionConfig(raw string) (map[string]interface{}, error) {
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, fmt.Errorf("value must be a valid JSON object: %w", err)
	}
	return decoded, nil
}

// UpgradeState migrates a 0.1.x (version 0) state: see state_upgrade.go.
func (r *eventDefinitionResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: rawStateUpgrader(r, chain(
			renameAttributes(v0ConfigRename),
			convertAttribute("state", "enabled", enabledFromState),
		)),
	}
}
