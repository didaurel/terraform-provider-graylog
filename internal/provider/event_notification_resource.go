// event_notification_resource.go - Terraform resource for Graylog event
// notifications (the delivery side of alerting — email/webhook/etc. that
// an event definition triggers).
//
// "configuration" is a JSON string, not a native schema, same reasoning as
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
// secret_configuration automatically) until their secret keys are added there
// too.
//
// A second, separate registry (NotificationConfigKeys) exists for a
// different problem: some notification types' responses pad a minimal
// request back with extra keys at server-side defaults (confirmed for
// email-notification-v1 — see that registry's doc comment), which
// would otherwise create a permanent diff. filterToReference
// (config_filter.go — shared with graylog_event_definition) filters
// the response against whatever the caller's own config/state already
// has, falling back to that registry only when there's nothing to
// reference at all (an import's first Read) — see config_filter.go's
// top comment and client.NotificationConfigKeys' for why it's a
// fallback, not a restrictive allowlist: Graylog itself already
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
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	_ resource.ResourceWithUpgradeState     = &eventNotificationResource{}
	_ resource.ResourceWithModifyPlan       = &eventNotificationResource{}
	_ resource.ResourceWithConfigValidators = &eventNotificationResource{}
)

// eventNotificationResource implements the graylog_event_notification resource
type eventNotificationResource struct {
	client *client.GraylogClient
}

// eventNotificationResourceModel maps the Terraform schema to Go types.
type eventNotificationResourceModel struct {
	ID                         types.String         `tfsdk:"id"`
	Title                      types.String         `tfsdk:"title"`
	Description                types.String         `tfsdk:"description"`
	Type                       types.String         `tfsdk:"type"`
	Configuration              jsontypes.Normalized `tfsdk:"configuration"`
	SecretConfiguration        jsontypes.Normalized `tfsdk:"secret_configuration"`
	SecretConfigurationVersion types.String         `tfsdk:"secret_configuration_version"`
	SecretKeysSet              types.Set            `tfsdk:"secret_keys_set"`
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
		// Version 1 (0.2.0): attribute renames, see UpgradeState.
		Version:     1,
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
			"configuration": schema.StringAttribute{
				Description: "Notification-type-specific configuration, as a JSON object (use jsonencode(...)), excluding 'type' (set via the type attribute above) and any secret/encrypted fields — put those in secret_configuration instead. Keys vary entirely by notification type; check Graylog's own event notification documentation for the type you're using. As of this writing this provider knows the secret fields of two types: http-notification-v1 (basic_auth, api_secret) and email-notification-v1 (none — it has no secret fields at all). Any other type works too, just without ModifyPlan's misplaced-secret-field protection until its secret fields (if any) are added.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
			},
			// WriteOnly, same idiom as graylog_input's secret_configuration.
			//
			// Unlike graylog_input, this MUST be resent on every Update
			// where it should stay set, not just when
			// secret_configuration_version changes: confirmed empirically that
			// Graylog wipes an omitted secret field here (notification
			// config is a strongly-typed per-type builder, not a
			// generic map like Input's configuration) — see
			// UpdateEventNotification's doc comment.
			"secret_configuration": schema.StringAttribute{
				Description: "Secret/encrypted notification-type-specific configuration keys (e.g. http-notification-v1's basic_auth), as a JSON object. WriteOnly: never stored in plan or state. Unlike graylog_input's secret_configuration, this is resent on every update as long as it's set in your Terraform configuration — omitting it here clears it in Graylog (confirmed empirically), it is not preserved. If a secret was set on Graylog outside this resource (the Graylog UI, or a pre-existing notification being imported) and secret_configuration is left unset here, an Update WILL silently clear it — ModifyPlan warns about this using secret_keys_set, below.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"secret_configuration_version": schema.StringAttribute{
				Description: "Arbitrary value; bump it to signal that secret_configuration should be re-applied after a plan where it's otherwise unchanged. Required to trigger an update when only secret_configuration's value changes, since a write-only value alone never produces a diff.",
				Optional:    true,
			},
			// Computed, populated on Read from {"is_set": true}-shaped
			// secret fields in Graylog's response (confirmed empirically
			// that an already-set secret comes back this way, same shape
			// as an input's single-GET encrypted field) — values
			// themselves are never read back, only which keys have one.
			// Exists purely so ModifyPlan can warn before an Update
			// silently clears a secret that secret_configuration doesn't
			// mention this apply (see secret_configuration's description).
			//
			// Deliberately NO UseStateForUnknown: unlike "id" (which
			// truly never changes after creation), this set CAN change
			// on every Update — a secret can be added or cleared.
			// UseStateForUnknown forces the planned value to equal the
			// prior state, so Terraform expects the post-apply value to
			// match that same prior state too; when an Update actually
			// adds or clears a secret, the real post-apply value
			// differs, and the framework reports "Provider produced
			// inconsistent result after apply" — confirmed the hard way
			// (audit n°16): leaving this attribute's planned value
			// genuinely Unknown on a changing plan (the framework's own
			// default for a Computed attribute with no value-stability
			// guarantee) is what's actually correct here, same lesson
			// as round 6's graylog_input.created_at reversal.
			"secret_keys_set": schema.SetAttribute{
				Description: "Secret/encrypted config keys currently set on the Graylog side (never their values) — informational, used by ModifyPlan's clearing warning.",
				ElementType: types.StringType,
				Computed:    true,
			},
		},
	}
}

// ConfigValidators requires secret_configuration_version whenever
// secret_configuration is set — same reasoning as graylog_input.
func (r *eventNotificationResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.RequiredTogether(
			path.MatchRoot("secret_configuration"),
			path.MatchRoot("secret_configuration_version"),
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

// Create decodes the config JSON (merged with type and secret_configuration)
// and calls the API to create the notification.
func (r *eventNotificationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eventNotificationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// secret_configuration is WriteOnly: the framework nulls it out of Plan
	// (and State) automatically, so the real value for this apply must
	// come from Config instead — same reasoning as graylog_input's
	// secret_configuration.
	var config eventNotificationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	notifConfig, err := decodeNotificationConfig(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	notifConfig["type"] = plan.Type.ValueString()

	// Always merge on Create: there's no prior state to compare a
	// version against.
	if err := mergeSecret(notifConfig, config.SecretConfiguration, "secret_configuration"); err != nil {
		resp.Diagnostics.AddError("Invalid secret_configuration", err.Error())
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

	// See Create: secret_configuration must come from Config, not Plan.
	var config eventNotificationResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	notifConfig, err := decodeNotificationConfig(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	notifConfig["type"] = plan.Type.ValueString()

	// Unlike graylog_input's Update, this is NOT gated on
	// secret_configuration_version having changed: confirmed empirically that
	// Graylog wipes an omitted secret field on this endpoint rather than
	// preserving it (see UpdateEventNotification's doc comment), so
	// secret_configuration must be resent on every Update for as long as it's
	// set, not just on a version bump.
	if err := mergeSecret(notifConfig, config.SecretConfiguration, "secret_configuration"); err != nil {
		resp.Diagnostics.AddError("Invalid secret_configuration", err.Error())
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

// ModifyPlan catches a secret/encrypted key placed in "configuration" instead
// of "secret_configuration" at plan time, same reasoning as graylog_input's
// ModifyPlan. Simpler than graylog_input's version: NotificationSecretKeys is
// a pure, hand-curated lookup (see internal/client/notifications.go), not a
// live API call, so there's no client-nil or network-error case to guard
// against here.
//
// It also warns, on Update only, about a secret this resource is about
// to silently clear: confirmed empirically (see UpdateEventNotification's
// doc comment) that an omitted secret key is WIPED, not preserved, on
// this endpoint — unlike graylog_input. A secret can end up set on
// Graylog's side without secret_configuration ever having been applied here
// (set through the Graylog UI, or a notification imported with an
// existing secret) — any attribute change on this resource would then
// clear it with no warning at all were it not for this check.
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

	// Create has no prior state, so there's nothing to compare against.
	// A plan that's a true no-op (req.Plan.Raw equals req.State.Raw —
	// nothing anywhere on this resource is changing) means no Update
	// will actually run, so nothing will be sent to Graylog either —
	// warning on every such plan (audit n°16's finding) would make it
	// fire on every single "tofu plan" for a notification whose secret
	// is managed outside Terraform entirely, training users to ignore
	// it by the time it's ever actually accurate.
	// config.SecretConfiguration.IsUnknown() (e.g. derived from a resource not
	// yet applied) is deliberately excluded here: we can't tell yet
	// whether a secret will actually be provided, so warning now would
	// risk a false "will be cleared" for a secret that's about to be
	// resent once the value resolves — audit n°29's finding. ModifyPlan
	// runs again with the real value at apply time (Terraform re-plans
	// once dependencies resolve), not on some separate future "plan".
	if !req.State.Raw.IsNull() && !req.Plan.Raw.Equal(req.State.Raw) && !config.SecretConfiguration.IsUnknown() {
		var state eventNotificationResourceModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}

		provided := providedSecretKeys(config.SecretConfiguration)

		var previouslySet []string
		resp.Diagnostics.Append(state.SecretKeysSet.ElementsAs(ctx, &previouslySet, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, k := range secretsToBeCleared(previouslySet, provided) {
			resp.Diagnostics.AddAttributeWarning(
				path.Root("secret_configuration"),
				"Secret will be cleared",
				fmt.Sprintf(
					"%q is set on Graylog but not provided in secret_configuration for this apply; Graylog clears an omitted secret on update instead of preserving it, so this apply will remove it. Include it in secret_configuration (with a bumped secret_configuration_version) if it should stay set.",
					k,
				),
			)
		}
	}

	if config.Type.IsUnknown() || config.Configuration.IsUnknown() || config.Configuration.IsNull() {
		return
	}

	secretKeys := client.NotificationSecretKeys(config.Type.ValueString())
	if len(secretKeys) == 0 {
		return
	}

	public, err := decodeNotificationConfig(config.Configuration.ValueString())
	if err != nil {
		// Create/Update will already surface this error themselves.
		return
	}

	for k := range public {
		if secretKeys[k] {
			resp.Diagnostics.AddAttributeError(
				path.Root("configuration"),
				"Secret field in configuration",
				fmt.Sprintf(
					"%q is a secret field for notification type %s: move it to secret_configuration (and set secret_configuration_version) so it is never stored in plan or state.",
					k, config.Type.ValueString(),
				),
			)
		}
	}

	for _, k := range duplicateSecretKeys(public, providedSecretKeys(config.SecretConfiguration)) {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("secret_configuration"),
			"Key set in both configuration and secret_configuration",
			fmt.Sprintf(
				"%q is set in both configuration and secret_configuration; the secret_configuration value is sent to Graylog and the configuration value is ignored.",
				k,
			),
		)
	}
}

// mapNotificationToState maps API response fields to the Terraform state
// model. secret_configuration/secret_configuration_version are intentionally
// untouched — same reasoning as graylog_input's mapInputToState.
// model.Configuration is read BEFORE being overwritten below, as the
// reference filterToReference (config_filter.go) filters the response against
// — see this file's top comment for why. secret_keys_set is populated from
// each secret key's {"is_set": true/false} response shape — see that
// attribute's schema description and ModifyPlan's secret-clearing warning.
func mapNotificationToState(notification *client.EventNotification, model *eventNotificationResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	reference := model.Configuration

	model.ID = types.StringValue(notification.ID)
	model.Title = types.StringValue(notification.Title)
	model.Description = types.StringValue(notification.Description)

	notifType, _ := notification.Config["type"].(string)
	model.Type = types.StringValue(notifType)

	secretKeys := client.NotificationSecretKeys(notifType)
	public := make(map[string]interface{}, len(notification.Config))
	setKeys := []attr.Value{}
	for k, v := range notification.Config {
		if k == "type" {
			continue
		}
		if secretKeys[k] {
			if m, ok := v.(map[string]interface{}); ok {
				if isSet, _ := m["is_set"].(bool); isSet {
					setKeys = append(setKeys, types.StringValue(k))
				}
			}
			continue
		}
		public[k] = v
	}
	model.SecretKeysSet = types.SetValueMust(types.StringType, setKeys)
	public = filterToReference(public, reference, func() (map[string]bool, bool) {
		return client.NotificationConfigKeys(notifType)
	})

	configJSON, err := json.Marshal(public)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}

// decodeNotificationConfig parses the "configuration"/"secret_configuration"
// attributes' JSON string into the map the Graylog API expects.
func decodeNotificationConfig(raw string) (map[string]interface{}, error) {
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, fmt.Errorf("configuration must be a valid JSON object: %w", err)
	}
	return decoded, nil
}

// UpgradeState migrates a 0.1.x (version 0) state: see state_upgrade.go.
func (r *eventNotificationResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: rawStateUpgrader(r, renameAttributes(v0SecretConfigRenames)),
	}
}
