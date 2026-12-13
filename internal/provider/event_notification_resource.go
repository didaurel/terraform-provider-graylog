// event_notification_resource.go - Terraform resource for Graylog event
// notifications (the delivery side of alerting — email/webhook/etc. that
// an event definition triggers).
//
// "config" is a JSON string, not a native schema, same reasoning as
// graylog_input's "configuration": its shape is entirely different per
// notification type (http-notification-v1 vs email-notification-v1 share
// nothing) — see internal/client/notifications.go.
//
// Unlike graylog_input, there's no API to discover which config keys are
// secret for a given type, so NotificationSecretKeys is a hand-curated
// registry instead of something fetched live — see that function's doc
// comment in internal/client/notifications.go. http-notification-v1 and
// email-notification-v1 are in that registry as of this writing (the
// latter with an empty set — confirmed to have no secret fields at
// all); other types work as a plain resource (nothing moves to
// secret_config automatically) until their secret keys are added there
// too.
//
// A second, separate registry (NotificationConfigKeys) exists for a
// different problem: some notification types' responses pad a minimal
// request back with extra keys at server-side defaults (confirmed for
// email-notification-v1 — see that registry's doc comment), which
// would otherwise create a permanent diff. filterNotificationConfigToReferenceKeys
// filters the response against whatever the caller's own config/state
// already has, falling back to that registry only when there's
// nothing to reference at all (an import's first Read) — see that
// function's doc comment and client.NotificationConfigKeys' for why
// it's a fallback, not a restrictive allowlist: Graylog itself already
// rejects a genuinely unknown config key (confirmed empirically for
// both http-notification-v1 and email-notification-v1), so this
// provider doesn't validate that independently.
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                     = &eventNotificationResource{}
	_ resource.ResourceWithConfigure        = &eventNotificationResource{}
	_ resource.ResourceWithImportState      = &eventNotificationResource{}
	_ resource.ResourceWithModifyPlan       = &eventNotificationResource{}
	_ resource.ResourceWithConfigValidators = &eventNotificationResource{}
)

// eventNotificationResource implements the graylog_event_notification resource
type eventNotificationResource struct {
	client *client.GraylogClient
}

// eventNotificationResourceModel maps the Terraform schema to Go types.
type eventNotificationResourceModel struct {
	ID                  types.String         `tfsdk:"id"`
	Title               types.String         `tfsdk:"title"`
	Description         types.String         `tfsdk:"description"`
	Type                types.String         `tfsdk:"type"`
	Config              jsontypes.Normalized `tfsdk:"config"`
	SecretConfig        jsontypes.Normalized `tfsdk:"secret_config"`
	SecretConfigVersion types.String         `tfsdk:"secret_config_version"`
}

// NewEventNotificationResource is the constructor called by the provider
func NewEventNotificationResource() resource.Resource {
	return &eventNotificationResource{}
}

// Metadata sets the resource type name: "graylog_event_notification"
func (r *eventNotificationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_notification"
}

// Schema defines the attributes available in the .tf file.
func (r *eventNotificationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog event notification (email, HTTP webhook, etc. — the delivery side of alerting, triggered by a graylog_event_definition)",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned notification ID",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the notification",
				Required:    true,
			},
			// Computed: Graylog always returns a description (an empty
			// string if none was set) — same reasoning/pattern as
			// graylog_role's description.
			"description": schema.StringAttribute{
				Description: "Description of the notification. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"type": schema.StringAttribute{
				Description: "Notification type (e.g. 'http-notification-v1'). Unlike graylog_input, Graylog nests this inside the config object on the wire; it's a separate attribute here for the same ergonomic reasons as graylog_input's type.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// Conservative default, same reasoning as
					// graylog_input's type: Graylog has no documented
					// notion of converting one notification type into
					// another. Not independently verified since
					// RequiresReplace is the safe direction either way
					// (a recreate where an in-place update would have
					// worked costs nothing but churn; the other way
					// around would risk a broken apply).
					stringplanmodifier.RequiresReplace(),
				},
			},
			"config": schema.StringAttribute{
				Description: "Notification-type-specific configuration, as a JSON object (use jsonencode(...)), excluding 'type' (set via the type attribute above) and any secret/encrypted fields — put those in secret_config instead. Keys vary entirely by notification type; check Graylog's own event notification documentation for the type you're using. As of this writing this provider knows the secret fields of two types: http-notification-v1 (basic_auth, api_secret) and email-notification-v1 (none — it has no secret fields at all). Any other type works too, just without ModifyPlan's misplaced-secret-field protection until its secret fields (if any) are added.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
			},
			// WriteOnly, same idiom as graylog_input's secret_configuration.
			//
			// Unlike graylog_input, this MUST be resent on every Update
			// where it should stay set, not just when
			// secret_config_version changes: confirmed empirically that
			// Graylog wipes an omitted secret field here (notification
			// config is a strongly-typed per-type builder, not a
			// generic map like Input's configuration) — see
			// UpdateEventNotification's doc comment.
			"secret_config": schema.StringAttribute{
				Description: "Secret/encrypted notification-type-specific configuration keys (e.g. http-notification-v1's basic_auth), as a JSON object. WriteOnly: never stored in plan or state. Unlike graylog_input's secret_configuration, this is resent on every update as long as it's set in config — omitting it here clears it in Graylog (confirmed empirically), it is not preserved.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"secret_config_version": schema.StringAttribute{
				Description: "Arbitrary value; bump it to signal that secret_config should be re-applied after a plan where it's otherwise unchanged. Required to trigger an update when only secret_config's value changes, since a write-only value alone never produces a diff.",
				Optional:    true,
			},
		},
	}
}

// ConfigValidators requires secret_config_version whenever secret_config
// is set — same reasoning as graylog_input.
func (r *eventNotificationResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.RequiredTogether(
			path.MatchRoot("secret_config"),
			path.MatchRoot("secret_config_version"),
		),
	}
}

// Configure receives the API client from the provider
func (r *eventNotificationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create decodes the config JSON (merged with type and secret_config)
// and calls the API to create the notification.
func (r *eventNotificationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eventNotificationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// secret_config is WriteOnly: the framework nulls it out of Plan
	// (and State) automatically, so the real value for this apply must
	// come from Config instead — same reasoning as graylog_input's
	// secret_configuration.
	var config eventNotificationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	notifConfig, err := decodeNotificationConfig(plan.Config.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid config", err.Error())
		return
	}
	notifConfig["type"] = plan.Type.ValueString()

	// Always merge on Create: there's no prior state to compare a
	// version against.
	if err := mergeSecretConfig(notifConfig, config.SecretConfig); err != nil {
		resp.Diagnostics.AddError("Invalid secret_config", err.Error())
		return
	}

	created, err := r.client.CreateEventNotification(ctx, plan.Title.ValueString(), descriptionValue(plan.Description), notifConfig)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating event notification",
			fmt.Sprintf("Could not create event notification %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	diags := mapNotificationToState(created, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current notification from Graylog and updates the
// Terraform state
func (r *eventNotificationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eventNotificationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	notification, err := r.client.GetEventNotification(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading event notification",
			fmt.Sprintf("Could not read event notification %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if notification == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := mapNotificationToState(notification, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *eventNotificationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan eventNotificationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state eventNotificationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// See Create: secret_config must come from Config, not Plan.
	var config eventNotificationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	notifConfig, err := decodeNotificationConfig(plan.Config.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid config", err.Error())
		return
	}
	notifConfig["type"] = plan.Type.ValueString()

	// Unlike graylog_input's Update, this is NOT gated on
	// secret_config_version having changed: confirmed empirically that
	// Graylog wipes an omitted secret field on this endpoint rather than
	// preserving it (see UpdateEventNotification's doc comment), so
	// secret_config must be resent on every Update for as long as it's
	// set, not just on a version bump.
	if err := mergeSecretConfig(notifConfig, config.SecretConfig); err != nil {
		resp.Diagnostics.AddError("Invalid secret_config", err.Error())
		return
	}

	updated, err := r.client.UpdateEventNotification(ctx, state.ID.ValueString(), plan.Title.ValueString(), descriptionValue(plan.Description), notifConfig)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating event notification",
			fmt.Sprintf("Could not update event notification %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := mapNotificationToState(updated, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the notification from Graylog
func (r *eventNotificationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eventNotificationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteEventNotification(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting event notification",
			fmt.Sprintf("Could not delete event notification %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_event_notification.example <id>`
func (r *eventNotificationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ModifyPlan catches a secret/encrypted key placed in "config" instead of
// "secret_config" at plan time, same reasoning as graylog_input's
// ModifyPlan. Simpler than graylog_input's version: NotificationSecretKeys
// is a pure, hand-curated lookup (see internal/client/notifications.go),
// not a live API call, so there's no client-nil or network-error case to
// guard against here.
func (r *eventNotificationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Destroy: no plan to validate.
	if req.Plan.Raw.IsNull() {
		return
	}

	var config eventNotificationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Type.IsUnknown() || config.Config.IsUnknown() || config.Config.IsNull() {
		return
	}

	secretKeys := client.NotificationSecretKeys(config.Type.ValueString())
	if len(secretKeys) == 0 {
		return
	}

	public, err := decodeNotificationConfig(config.Config.ValueString())
	if err != nil {
		// Create/Update will already surface this error themselves.
		return
	}

	for k := range public {
		if secretKeys[k] {
			resp.Diagnostics.AddAttributeError(
				path.Root("config"),
				"Secret field in config",
				fmt.Sprintf(
					"%q is a secret field for notification type %s: move it to secret_config (and set secret_config_version) so it is never stored in plan or state.",
					k, config.Type.ValueString(),
				),
			)
		}
	}

	if config.SecretConfig.IsNull() || config.SecretConfig.IsUnknown() || config.SecretConfig.ValueString() == "" {
		return
	}
	secretValues, err := decodeNotificationConfig(config.SecretConfig.ValueString())
	if err != nil {
		// Create/Update will already surface this error themselves.
		return
	}
	for k := range secretValues {
		if _, ok := public[k]; ok {
			resp.Diagnostics.AddAttributeWarning(
				path.Root("secret_config"),
				"Key set in both config and secret_config",
				fmt.Sprintf(
					"%q is set in both config and secret_config; the secret_config value is sent to Graylog and the config value is ignored.",
					k,
				),
			)
		}
	}
}

// mapNotificationToState maps API response fields to the Terraform state
// model. secret_config/secret_config_version are intentionally untouched
// — same reasoning as graylog_input's mapInputToState. model.Config is
// read BEFORE being overwritten below, as the reference
// filterNotificationConfigToReferenceKeys filters the response
// against — see that function's doc comment, and this file's top
// comment, for why.
func mapNotificationToState(notification *client.EventNotification, model *eventNotificationResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	reference := model.Config

	model.ID = types.StringValue(notification.ID)
	model.Title = types.StringValue(notification.Title)
	model.Description = types.StringValue(notification.Description)

	notifType, _ := notification.Config["type"].(string)
	model.Type = types.StringValue(notifType)

	secretKeys := client.NotificationSecretKeys(notifType)
	public := make(map[string]interface{}, len(notification.Config))
	for k, v := range notification.Config {
		if k == "type" || secretKeys[k] {
			continue
		}
		public[k] = v
	}
	public = filterNotificationConfigToReferenceKeys(public, reference, notifType)

	configJSON, err := json.Marshal(public)
	if err != nil {
		diags.AddError("Error encoding config", err.Error())
		return diags
	}
	model.Config = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}

// mergeSecretConfig decodes secret (if set) and merges its keys into
// target, so its values are actually sent to Graylog instead of being
// silently dropped. Unlike graylog_input's mergeSecretConfiguration,
// every caller here must call this unconditionally whenever
// secret_config is set — see Update's doc comment for why.
func mergeSecretConfig(target map[string]interface{}, secret jsontypes.Normalized) error {
	if secret.IsNull() || secret.ValueString() == "" {
		return nil
	}

	var secretValues map[string]interface{}
	if err := json.Unmarshal([]byte(secret.ValueString()), &secretValues); err != nil {
		return fmt.Errorf("secret_config must be a valid JSON object: %w", err)
	}
	for k, v := range secretValues {
		target[k] = v
	}
	return nil
}

// decodeNotificationConfig parses the "config"/"secret_config"
// attributes' JSON string into the map the Graylog API expects.
func decodeNotificationConfig(raw string) (map[string]interface{}, error) {
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, fmt.Errorf("config must be a valid JSON object: %w", err)
	}
	return decoded, nil
}

// notificationReferenceKeys returns the set of config keys to keep
// when filtering an API response into state, and whether any
// restriction applies at all — same contract and same reasoning as
// event_definition_resource.go's referenceConfigKeys: prefer the
// caller's own reference (plan on Create/Update, prior state on a
// plain Read) over the static client.NotificationConfigKeys fallback,
// which only matters when there's no model to read from at all (an
// import's first Read).
func notificationReferenceKeys(model jsontypes.Normalized, notificationType string) (map[string]bool, bool) {
	if !model.IsNull() && !model.IsUnknown() && model.ValueString() != "" {
		var decoded map[string]interface{}
		if err := json.Unmarshal([]byte(model.ValueString()), &decoded); err == nil {
			keys := make(map[string]bool, len(decoded))
			for k := range decoded {
				keys[k] = true
			}
			return keys, true
		}
	}
	return client.NotificationConfigKeys(notificationType)
}

// filterNotificationConfigToReferenceKeys returns a copy of full
// containing only the keys notificationReferenceKeys selects for
// reference/notificationType, or full unchanged if nothing restricts
// this notificationType at all. A key present but JSON-null is also
// dropped — same reasoning as event_definition_resource.go's
// filterConfigToReferenceKeys.
func filterNotificationConfigToReferenceKeys(full map[string]interface{}, reference jsontypes.Normalized, notificationType string) map[string]interface{} {
	refKeys, ok := notificationReferenceKeys(reference, notificationType)
	if !ok {
		return full
	}
	filtered := make(map[string]interface{}, len(refKeys))
	for k := range refKeys {
		if v, ok := full[k]; ok && v != nil {
			filtered[k] = v
		}
	}
	return filtered
}
