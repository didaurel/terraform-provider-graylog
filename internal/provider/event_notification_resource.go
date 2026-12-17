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
	"sort"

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
	SecretKeysSet       types.Set            `tfsdk:"secret_keys_set"`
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
				Description: "Secret/encrypted notification-type-specific configuration keys (e.g. http-notification-v1's basic_auth), as a JSON object. WriteOnly: never stored in plan or state. Unlike graylog_input's secret_configuration, this is resent on every update as long as it's set in config — omitting it here clears it in Graylog (confirmed empirically), it is not preserved. If a secret was set on Graylog outside this resource (the Graylog UI, or a pre-existing notification being imported) and secret_config is left unset here, an Update WILL silently clear it — ModifyPlan warns about this using secret_keys_set, below.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"secret_config_version": schema.StringAttribute{
				Description: "Arbitrary value; bump it to signal that secret_config should be re-applied after a plan where it's otherwise unchanged. Required to trigger an update when only secret_config's value changes, since a write-only value alone never produces a diff.",
				Optional:    true,
			},
			// Computed, populated on Read from {"is_set": true}-shaped
			// secret fields in Graylog's response (confirmed empirically
			// that an already-set secret comes back this way, same shape
			// as an input's single-GET encrypted field) — values
			// themselves are never read back, only which keys have one.
			// Exists purely so ModifyPlan can warn before an Update
			// silently clears a secret that secret_config doesn't
			// mention this apply (see secret_config's description).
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
//
// It also warns, on Update only, about a secret this resource is about
// to silently clear: confirmed empirically (see UpdateEventNotification's
// doc comment) that an omitted secret key is WIPED, not preserved, on
// this endpoint — unlike graylog_input. A secret can end up set on
// Graylog's side without secret_config ever having been applied here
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
	// config.SecretConfig.IsUnknown() (e.g. derived from a resource not
	// yet applied) is deliberately excluded here: we can't tell yet
	// whether a secret will actually be provided, so warning now would
	// risk a false "will be cleared" for a secret that's about to be
	// resent once the value resolves — audit n°29's finding. ModifyPlan
	// runs again with the real value at apply time (Terraform re-plans
	// once dependencies resolve), not on some separate future "plan".
	if !req.State.Raw.IsNull() && !req.Plan.Raw.Equal(req.State.Raw) && !config.SecretConfig.IsUnknown() {
		var state eventNotificationResourceModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}

		provided := map[string]bool{}
		if !config.SecretConfig.IsNull() && config.SecretConfig.ValueString() != "" {
			if secretValues, err := decodeNotificationConfig(config.SecretConfig.ValueString()); err == nil {
				for k := range secretValues {
					provided[k] = true
				}
			}
		}

		var previouslySet []string
		resp.Diagnostics.Append(state.SecretKeysSet.ElementsAs(ctx, &previouslySet, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, k := range secretsToBeCleared(previouslySet, provided) {
			resp.Diagnostics.AddAttributeWarning(
				path.Root("secret_config"),
				"Secret will be cleared",
				fmt.Sprintf(
					"%q is set on Graylog but not provided in secret_config for this apply; Graylog clears an omitted secret on update instead of preserving it, so this apply will remove it. Include it in secret_config (with a bumped secret_config_version) if it should stay set.",
					k,
				),
			)
		}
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

// secretsToBeCleared returns, sorted, the keys in previouslySet that
// aren't in provided — the pure part of ModifyPlan's clearing warning,
// pulled out so it can be unit-tested without needing a real plan/state
// (same reasoning as config_filter.go's filterToReference).
func secretsToBeCleared(previouslySet []string, provided map[string]bool) []string {
	var cleared []string
	for _, k := range previouslySet {
		if !provided[k] {
			cleared = append(cleared, k)
		}
	}
	sort.Strings(cleared)
	return cleared
}

// mapNotificationToState maps API response fields to the Terraform state
// model. secret_config/secret_config_version are intentionally untouched
// — same reasoning as graylog_input's mapInputToState. model.Config is
// read BEFORE being overwritten below, as the reference filterToReference
// (config_filter.go) filters the response against — see this file's
// top comment for why. secret_keys_set is populated from each secret
// key's {"is_set": true/false} response shape — see that attribute's
// schema description and ModifyPlan's secret-clearing warning.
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
