// input_resource.go - Terraform resource for Graylog inputs
//
// Scoped to global inputs only for v1 (every input on this Graylog
// instance was created global, and a node-specific input would need an
// extra "node" attribute tying it to one cluster member's opaque node ID
// — more complexity than warranted for a first pass, same reasoning as
// index set rotation strategies).
//
// "configuration" is a JSON string, not a native schema, because its
// shape is entirely different per input type (syslog UDP vs GELF HTTP vs
// AWS inputs share nothing) — see internal/client/inputs.go.
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                     = &inputResource{}
	_ resource.ResourceWithConfigure        = &inputResource{}
	_ resource.ResourceWithImportState      = &inputResource{}
	_ resource.ResourceWithModifyPlan       = &inputResource{}
	_ resource.ResourceWithConfigValidators = &inputResource{}
)

// inputResource implements the graylog_input resource
type inputResource struct {
	client *client.GraylogClient
}

// inputResourceModel maps the Terraform schema to Go types.
type inputResourceModel struct {
	ID                         types.String         `tfsdk:"id"`
	Title                      types.String         `tfsdk:"title"`
	Type                       types.String         `tfsdk:"type"`
	Configuration              jsontypes.Normalized `tfsdk:"configuration"`
	SecretConfiguration        jsontypes.Normalized `tfsdk:"secret_configuration"`
	SecretConfigurationVersion types.String         `tfsdk:"secret_configuration_version"`
	CreatorUserID              types.String         `tfsdk:"creator_user_id"`
	CreatedAt                  types.String         `tfsdk:"created_at"`
	Started                    types.Bool           `tfsdk:"started"`
	State                      types.String         `tfsdk:"state"`
	StaticFields               types.Map            `tfsdk:"static_fields"`
}

// NewInputResource is the constructor called by the provider
func NewInputResource() resource.Resource {
	return &inputResource{}
}

// Metadata sets the resource type name: "graylog_input"
func (r *inputResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_input"
}

// Schema defines the attributes available in the .tf file.
func (r *inputResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a global Graylog input (message intake, e.g. syslog, GELF)",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned input ID",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the input",
				Required:    true,
			},
			"type": schema.StringAttribute{
				Description: "Fully qualified Java class name of the input type (e.g. 'org.graylog2.inputs.gelf.http.GELFHttpInput', 'org.graylog2.inputs.syslog.udp.SyslogUDPInput')",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// Changing the input type means a fundamentally
					// different configuration shape; Graylog has no
					// notion of converting one input type into another.
					stringplanmodifier.RequiresReplace(),
				},
			},
			// CustomType: jsontypes.NormalizedType compares JSON by content
			// (ignoring key order/whitespace) rather than by raw text —
			// without it, a user writing JSON via heredoc/file() instead
			// of jsonencode() would see a perpetual diff on every plan
			// even when nothing meaningfully changed.
			"configuration": schema.StringAttribute{
				Description: "Input-type-specific configuration, as a JSON object (use jsonencode(...)), excluding any secret/encrypted fields (is_encrypted: true per Graylog's /system/inputs/types/{type}) — put those in secret_configuration instead. Keys vary entirely by input type — see Graylog's input documentation for the type you're using.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
			},
			// WriteOnly, same idiom as graylog_user's password_wo: never
			// persisted in plan or state (requires Terraform/OpenTofu
			// >= 1.11). A write-only value can't produce a diff by
			// itself, so secret_configuration_version is what actually
			// triggers Update when a secret changes. Leave both unset
			// for input types with no secret fields.
			"secret_configuration": schema.StringAttribute{
				Description: "Secret/encrypted input-type-specific configuration keys (e.g. GELF TCP's tls_key_password), as a JSON object. WriteOnly: never stored in plan or state. Bump secret_configuration_version to apply a change. Removing a key here does not clear it in Graylog: an encrypted field omitted from an update is left unchanged server-side (confirmed empirically), so it stays stored, unused, rather than being erased.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"secret_configuration_version": schema.StringAttribute{
				Description: "Arbitrary value; change it to signal that secret_configuration should be re-applied. Required to actually trigger an update when only secret_configuration changes, since a write-only value alone never produces a diff.",
				Optional:    true,
			},
			// No UseStateForUnknown here — a real user report (2026-12-22)
			// confirmed Graylog re-stamps creator_user_id to whatever
			// identity performs an update (not just create), the same
			// "assumed never changes" mistake already made and reverted
			// for created_at (see below): an input originally created by
			// a different token/user than the one running
			// Terraform/OpenTofu got its creator_user_id silently
			// overwritten on update, which UseStateForUnknown masked
			// from Create but not from a real Update apply.
			"creator_user_id": schema.StringAttribute{
				Description: "ID of the user that most recently created or updated the input (computed by Graylog; Graylog re-stamps this on every update, not just creation)",
				Computed:    true,
			},
			// No UseStateForUnknown here, unlike graylog_index_set/
			// graylog_stream's created_at — confirmed via a real
			// acceptance test failure ("Provider produced inconsistent
			// result after apply") that Graylog re-stamps created_at on
			// every PUT /system/inputs/{id}, even though the input's ID
			// doesn't change. Not a generic "created_at never changes"
			// rule; this endpoint specifically touches it on update.
			"created_at": schema.StringAttribute{
				Description: "Timestamp the input was last created/updated at (computed by Graylog; Graylog re-stamps this on every update, not just creation)",
				Computed:    true,
			},
			// Graylog starts every input automatically on creation, on
			// every cluster node (confirmed empirically, single node on
			// this dev instance — unlike graylog_stream, which is created
			// paused). Default true preserves that behavior for anyone not
			// setting this explicitly; set to false to stop it. Uses the
			// cluster-wide /cluster/inputstates endpoints, not the
			// single-node /system/inputstates ones — those only acted on
			// whichever node happened to receive the request (per that
			// endpoint's own "... on this node" error message), which would
			// cause drift on an actual multi-node cluster (e.g. the
			// official Helm chart's default), though that specific
			// multi-node consequence is inferred, not reproduced here.
			"started": schema.BoolAttribute{
				Description: "Whether the input should be running, cluster-wide. Defaults to true (Graylog's own default behavior on creation).",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			// Computed only — this reflects Graylog's actual reported run
			// state, aggregated across every cluster node (see
			// aggregateInputState). "STOPPED" is synthesized locally when
			// the input isn't present on any node (Graylog has no such
			// value of its own — confirmed empirically, absence of a state
			// record is how "stopped" is represented).
			"state": schema.StringAttribute{
				Description: "The input's current run state, aggregated across every cluster node: \"RUNNING\" if running on every node where present, otherwise the first other state found (e.g. FAILED on one node while RUNNING on another); \"STOPPED\" if present on no node. A transient value like STARTING can briefly appear right after a change.",
				Computed:    true,
			},
			// There is no bulk-replace endpoint for static fields, only a
			// per-key add (an upsert) and a per-key delete (see
			// internal/client/inputs.go's AddInputStaticField/
			// DeleteInputStaticField) — Update diffs old vs. new and calls
			// those accordingly. Always present as {} in Graylog's own
			// response (confirmed empirically), so Computed with an empty
			// default matches that rather than needing a null case.
			"static_fields": schema.MapAttribute{
				Description: "Static key/value fields Graylog adds to every message from this input. Defaults to {}.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     mapdefault.StaticValue(types.MapValueMust(types.StringType, map[string]attr.Value{})),
			},
		},
	}
}

// ConfigValidators requires secret_configuration_version whenever
// secret_configuration is set — without a version to bump, a later
// rotation of the secret's value would have no way to trigger an Update
// at all (a WriteOnly attribute never produces a diff by itself).
func (r *inputResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.RequiredTogether(
			path.MatchRoot("secret_configuration"),
			path.MatchRoot("secret_configuration_version"),
		),
	}
}

// Configure receives the API client from the provider
func (r *inputResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create decodes the configuration JSON (merged with secret_configuration)
// and calls the API to create the input.
func (r *inputResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan inputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// secret_configuration is WriteOnly: the framework nulls it out of
	// Plan (and State) automatically, so the real value for this apply
	// must come from Config instead — same reasoning as graylog_user's
	// password_wo.
	var config inputResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	configuration, err := decodeInputConfiguration(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	if err := mergeSecretConfiguration(configuration, config.SecretConfiguration); err != nil {
		resp.Diagnostics.AddError("Invalid secret_configuration", err.Error())
		return
	}

	created, err := r.client.CreateInput(ctx, plan.Title.ValueString(), plan.Type.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating input",
			fmt.Sprintf("Could not create input %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	// Record the id as soon as the input itself exists — if StopInputCluster
	// below fails, the input is still tracked in state (and gets marked
	// tainted/replaced) instead of becoming an orphan Terraform doesn't
	// know about, which would otherwise cause a duplicate on the next
	// apply. Same reasoning applies to graylog_stream's Create.
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	staticFields, diags := extractStringMap(ctx, plan.StaticFields)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	for key, value := range staticFields {
		if err := r.client.AddInputStaticField(ctx, created.ID, key, value); err != nil {
			resp.Diagnostics.AddError(
				"Error adding static field",
				fmt.Sprintf("Input %s was created but static field %q could not be added: %s", created.ID, key, err),
			)
			return
		}
	}

	// Graylog starts every input automatically, cluster-wide — but
	// confirmed empirically (2026-12-17, via Graylog's own server log)
	// that EACH AddInputStaticField call triggers an internal stop+
	// restart cycle of the input, and adding more than one in quick
	// succession (exactly what the loop above does) can race against
	// itself and leave the input TERMINATED — a genuinely dead state,
	// not just "not started yet" (InputStateListener logged
	// STARTING -> RUNNING -> STOPPING -> STOPPED -> STARTING ->
	// STOPPING -> STOPPED -> TERMINATED -> RUNNING -> TERMINATED for
	// two back-to-back static field adds on one input). Asserting the
	// desired run state AFTER static fields are set, unconditionally
	// rather than only ever stopping when Started is false, is what
	// actually fixes this: Start is idempotent-safe to call on an
	// already-running input, so this costs nothing in the common case
	// and recovers from the TERMINATED case when it happens.
	if plan.Started.ValueBool() {
		if err := r.client.StartInputCluster(ctx, created.ID); err != nil {
			resp.Diagnostics.AddError(
				"Error starting input",
				fmt.Sprintf("Input %s was created but could not be started: %s", created.ID, err),
			)
			return
		}
	} else {
		if err := r.client.StopInputCluster(ctx, created.ID); err != nil {
			resp.Diagnostics.AddError(
				"Error stopping input",
				fmt.Sprintf("Input %s was created but could not be stopped: %s", created.ID, err),
			)
			return
		}
	}

	refreshed, err := r.client.GetInput(ctx, created.ID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading input",
			fmt.Sprintf("Could not read input %s after setting static fields: %s", created.ID, err),
		)
		return
	}

	states, err := waitForInputPresence(ctx, r.client, created.ID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading input state",
			fmt.Sprintf("Could not read run state for input %s: %s", created.ID, err),
		)
		return
	}

	diags = r.mapInputToState(ctx, refreshed, &plan)
	resp.Diagnostics.Append(diags...)
	// plan.Started already holds the value just acted on — leave it as
	// is (see aggregateInputState's doc comment for why reading it back
	// here would be unsafe on a multi-node cluster). Only "state" comes
	// from the real aggregated result.
	_, currentState := aggregateInputState(states, created.ID)
	plan.State = types.StringValue(currentState)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current input from Graylog and updates the Terraform state
func (r *inputResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state inputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input, err := r.client.GetInput(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading input",
			fmt.Sprintf("Could not read input %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if input == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	states, err := waitForInputPresence(ctx, r.client, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading input state",
			fmt.Sprintf("Could not read run state for input %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := r.mapInputToState(ctx, input, &state)
	resp.Diagnostics.Append(diags...)
	// Read has no "known" plan value to stay consistent with, so (unlike
	// Create/Update) both started and state come from the real aggregated
	// result here.
	started, currentState := aggregateInputState(states, state.ID.ValueString())
	state.Started = types.BoolValue(started)
	state.State = types.StringValue(currentState)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *inputResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan inputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state inputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// See Create: secret_configuration must come from Config, not Plan.
	var config inputResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	configuration, err := decodeInputConfiguration(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	// Only merge (and resend) the secret when secret_configuration_version
	// actually changed — same gating as graylog_user's password_wo/
	// ChangePassword. Confirmed empirically that omitting an unchanged
	// encrypted field from the PUT body leaves Graylog's existing value
	// in place (see mergeSecretConfiguration's doc comment), so there's
	// no need to resend and have Graylog re-encrypt the secret on every
	// update that only touches an unrelated public field.
	if plan.SecretConfigurationVersion.ValueString() != state.SecretConfigurationVersion.ValueString() {
		if err := mergeSecretConfiguration(configuration, config.SecretConfiguration); err != nil {
			resp.Diagnostics.AddError("Invalid secret_configuration", err.Error())
			return
		}
	}

	_, err = r.client.UpdateInput(ctx, state.ID.ValueString(), plan.Title.ValueString(), plan.Type.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating input",
			fmt.Sprintf("Could not update input %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	oldStaticFields, diags := extractStringMap(ctx, state.StaticFields)
	resp.Diagnostics.Append(diags...)
	newStaticFields, newSfDiags := extractStringMap(ctx, plan.StaticFields)
	resp.Diagnostics.Append(newSfDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// No bulk-replace endpoint (see the schema's doc comment): remove keys
	// no longer present, then upsert only keys that are new or whose value
	// changed — see staticFieldsDiff's doc comment.
	toDelete, toUpsert := staticFieldsDiff(oldStaticFields, newStaticFields)
	for _, key := range toDelete {
		if err := r.client.DeleteInputStaticField(ctx, state.ID.ValueString(), key); err != nil {
			resp.Diagnostics.AddError(
				"Error removing static field",
				fmt.Sprintf("Could not remove static field %q from input %s: %s", key, state.ID.ValueString(), err),
			)
			return
		}
	}
	for key, value := range toUpsert {
		if err := r.client.AddInputStaticField(ctx, state.ID.ValueString(), key, value); err != nil {
			resp.Diagnostics.AddError(
				"Error setting static field",
				fmt.Sprintf("Could not set static field %q on input %s: %s", key, state.ID.ValueString(), err),
			)
			return
		}
	}

	// Asserted AFTER static fields, unconditionally (not gated on
	// plan.Started != state.Started) — see Create's identical logic for
	// why: each static field add/delete triggers an internal stop+
	// restart cycle, and the toDelete/toUpsert loops above can fire
	// several of those in quick succession, which can leave the input
	// TERMINATED even when the desired started value never changed.
	if plan.Started.ValueBool() {
		err = r.client.StartInputCluster(ctx, state.ID.ValueString())
	} else {
		err = r.client.StopInputCluster(ctx, state.ID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error changing input run state",
			fmt.Sprintf("Could not change run state for input %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	refreshed, err := r.client.GetInput(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading input",
			fmt.Sprintf("Could not read input %s after setting static fields: %s", state.ID.ValueString(), err),
		)
		return
	}

	states, err := waitForInputPresence(ctx, r.client, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading input state",
			fmt.Sprintf("Could not read run state for input %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags = r.mapInputToState(ctx, refreshed, &plan)
	resp.Diagnostics.Append(diags...)
	// plan.Started already holds the value just acted on — same reasoning
	// as Create, see aggregateInputState's doc comment.
	_, currentState := aggregateInputState(states, state.ID.ValueString())
	plan.State = types.StringValue(currentState)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the input from Graylog
func (r *inputResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state inputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteInput(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting input",
			fmt.Sprintf("Could not delete input %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_input.example <id>`
func (r *inputResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ModifyPlan catches a secret/encrypted key placed in "configuration"
// instead of "secret_configuration" at plan time, rather than letting it
// fail later as a confusing "Provider produced inconsistent result after
// apply" (the key would silently vanish from configuration on the
// following Read, since mapInputToState drops every is_encrypted key).
// It also warns if a key is set in both attributes, since
// secret_configuration silently wins today with no indication the
// configuration copy is ignored.
//
// Reads everything from req.Config, not req.Plan: Type/Configuration are
// identical in both here (Required, no plan modifiers), but
// secret_configuration (WriteOnly) only ever has a real value in Config —
// using Config for all three keeps this one consistent read instead of
// two.
func (r *inputResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Destroy: no plan to validate.
	if req.Plan.Raw.IsNull() {
		return
	}
	// Provider not configured yet (e.g. a `terraform validate` run with
	// no credentials available) — can't call the API to look up which
	// fields are encrypted.
	if r.client == nil {
		return
	}

	var config inputResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Type/configuration may still be unknown if derived from another
	// resource's computed output; nothing to validate yet in that case —
	// this same check runs again once they're known. Configuration is
	// Required, so Null here means an incomplete config that
	// ValidateConfig/Create will already reject on its own.
	if config.Type.IsUnknown() || config.Configuration.IsUnknown() || config.Configuration.IsNull() {
		return
	}

	encryptedKeys, diags := r.encryptedFieldNames(ctx, config.Type.ValueString())
	resp.Diagnostics.Append(diags...)
	if diags.HasError() || len(encryptedKeys) == 0 {
		return
	}

	public, err := decodeInputConfiguration(config.Configuration.ValueString())
	if err != nil {
		// Create/Update will already surface this error themselves.
		return
	}

	for k := range public {
		if encryptedKeys[k] {
			resp.Diagnostics.AddAttributeError(
				path.Root("configuration"),
				"Encrypted field in configuration",
				fmt.Sprintf(
					"%q is an encrypted field for input type %s: move it to secret_configuration (and set secret_configuration_version) so it is never stored in plan or state.",
					k, config.Type.ValueString(),
				),
			)
		}
	}

	if config.SecretConfiguration.IsNull() || config.SecretConfiguration.IsUnknown() || config.SecretConfiguration.ValueString() == "" {
		return
	}
	secretValues, err := decodeInputConfiguration(config.SecretConfiguration.ValueString())
	if err != nil {
		// Create/Update will already surface this error themselves.
		return
	}
	for k := range secretValues {
		if _, ok := public[k]; ok {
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
}

// mapInputToState maps API response fields to the Terraform state model.
// secret_configuration/secret_configuration_version are intentionally
// untouched: the framework already handles nulling secret_configuration
// out of state on its own (WriteOnly), and the version is a normal
// attribute that round-trips from plan automatically.
func (r *inputResource) mapInputToState(ctx context.Context, input *client.Input, model *inputResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	reference := model.Configuration // captured before being overwritten below

	model.ID = types.StringValue(input.ID)
	model.Title = types.StringValue(input.Title)
	model.Type = types.StringValue(input.Type)
	model.CreatorUserID = types.StringValue(input.CreatorUserID)
	model.CreatedAt = types.StringValue(normalizeTimestamp(input.CreatedAt))

	// configuration only ever holds the non-secret keys: anything
	// is_encrypted (per the input type's own metadata — the authoritative
	// source, see EncryptedFieldNames' doc comment) is dropped entirely
	// here rather than echoed back in any form, since secret_configuration
	// (WriteOnly) is the only place a secret key's value is ever allowed
	// to exist in Terraform's world.
	encryptedKeys, encDiags := r.encryptedFieldNames(ctx, input.Type)
	diags.Append(encDiags...)
	if diags.HasError() {
		return diags
	}

	public := make(map[string]interface{}, len(input.Attributes))
	for k, v := range input.Attributes {
		if encryptedKeys[k] {
			continue
		}
		public[k] = v
	}

	// Graylog pads a minimal configuration back with extra keys at
	// server-side defaults (confirmed empirically, 2026-12-22, via a real
	// user-reported "Provider produced inconsistent result after apply"
	// on org.graylog2.inputs.gelf.http.GELFHttpInput: a 4-key
	// configuration came back with 7 extra keys like
	// decompress_size_limit/enable_cors/number_worker_threads). Same
	// padding problem as event_definition/event_notification/lookup_
	// cache/lookup_data_adapter (see config_filter.go's top comment) —
	// filtered the same way. There's no static per-input-type key
	// registry here either (far more input types than notification/event
	// processor types, and this provider doesn't maintain one), so the
	// no-reference fallback (terraform import's first Read) is
	// nonNullKeys, same as the lookup resources.
	filtered := filterToReference(public, reference, func() (map[string]bool, bool) {
		return nonNullKeys(public), true
	})

	configJSON, err := json.Marshal(filtered)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	staticFields, sfDiags := types.MapValueFrom(ctx, types.StringType, input.StaticFields)
	diags.Append(sfDiags...)
	model.StaticFields = staticFields

	return diags
}

// waitForInputPresence calls ListClusterInputStates, retrying a few times
// with a short delay if the given input isn't present in the result at
// all yet. Confirmed empirically (2026-12-17, against a disposable
// single-node Graylog + Data Node stack used to validate CI feasibility):
// a brand-new or just-updated input can take a short but non-negligible
// moment to actually appear in Graylog's live run-state bookkeeping — long
// enough that an immediate read sees it as entirely absent, not just
// transiently non-RUNNING, which aggregateInputState (below) would
// otherwise report as a real "STOPPED". The window was wide enough to
// make graylog_input's static_fields acceptance test fail 100% of the
// time on that stack, but not reproducible via any manually-timed curl
// sequence — consistent with it being a genuine, if narrow, race that
// only a tight loop of back-to-back native HTTP calls (no per-request
// process-spawn overhead) can actually hit.
//
// Bounded, not infinite: if the input still isn't present after
// maxPresenceCheckAttempts, callers get back the last observed snapshot
// and treat "still absent" as a real stop, exactly as before this fix —
// this only buys a brief, cheap grace period, it doesn't change behavior
// for an input that's genuinely, persistently stopped.
const (
	maxPresenceCheckAttempts = 5
	presenceCheckDelay       = 200 * time.Millisecond
)

func waitForInputPresence(ctx context.Context, c *client.GraylogClient, id string) (map[string][]client.InputState, error) {
	var states map[string][]client.InputState
	for attempt := 0; attempt < maxPresenceCheckAttempts; attempt++ {
		var err error
		states, err = c.ListClusterInputStates(ctx)
		if err != nil {
			return nil, err
		}
		if inputPresentInStates(states, id) {
			return states, nil
		}
		select {
		case <-ctx.Done():
			return states, nil
		case <-time.After(presenceCheckDelay):
		}
	}
	return states, nil
}

// inputPresentInStates reports whether id appears in states at all, on
// any node, regardless of what state it's reported in.
func inputPresentInStates(states map[string][]client.InputState, id string) bool {
	for _, nodeStates := range states {
		for _, s := range nodeStates {
			if s.ID == id {
				return true
			}
		}
	}
	return false
}

// aggregateInputState reconciles one input's run state across every
// cluster node (states, from ListClusterInputStates) into (started, state).
// started is true if the input is present on at least one node (absent
// everywhere, "STOPPED", is synthesized locally the same way as the old
// single-node 404 — Graylog has no "STOPPED" state of its own). state is
// "RUNNING" only if every node where the input is present reports RUNNING;
// otherwise it's the first non-RUNNING state found, surfacing a
// node-disagreement (e.g. one node FAILED while another is RUNNING) rather
// than hiding it behind a possibly-stale single value. Node IDs are sorted
// before iterating so this is deterministic — map iteration order in Go
// is not, and this result is used for acceptance-test assertions too.
//
// Deliberately a pure function, not a direct model-setter: Create/Update
// must NOT overwrite "started" with this result (see their call sites) —
// right after StartInputCluster/StopInputCluster, other cluster nodes
// apply that change asynchronously, so a node that hasn't caught up yet
// would make this return a "started" that contradicts the plan's known
// value and fail with "Provider produced inconsistent result after apply"
// (identified as a real risk by audit n°24, not yet hit in practice: this
// dev instance only has one node, where the local change is effectively
// immediate). Only Read(), which has no "known" value to be consistent
// with, uses this for started too.
func aggregateInputState(states map[string][]client.InputState, id string) (started bool, state string) {
	nodeIDs := make([]string, 0, len(states))
	for nodeID := range states {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Strings(nodeIDs)

	present := false
	allRunning := true
	firstNonRunning := ""
	for _, nodeID := range nodeIDs {
		for _, s := range states[nodeID] {
			if s.ID != id {
				continue
			}
			present = true
			if s.State != "RUNNING" {
				allRunning = false
				if firstNonRunning == "" {
					firstNonRunning = s.State
				}
			}
		}
	}

	if !present {
		return false, "STOPPED"
	}
	if allRunning {
		return true, "RUNNING"
	}
	return true, firstNonRunning
}

// encryptedFieldNames fetches the input type's configuration metadata and
// returns the set of keys that are secret (is_encrypted: true). A type
// Graylog doesn't recognize (e.g. a plugin not installed on this
// instance) is treated as "no known encrypted fields" rather than an
// error — there's nothing more specific to say or do about it.
func (r *inputResource) encryptedFieldNames(ctx context.Context, inputType string) (map[string]bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	def, err := r.client.GetInputType(ctx, inputType)
	if err != nil {
		diags.AddError(
			"Error reading input type metadata",
			fmt.Sprintf("Could not determine which configuration keys are encrypted for input type %s: %s", inputType, err),
		)
		return nil, diags
	}
	if def == nil {
		return map[string]bool{}, diags
	}
	return def.EncryptedFieldNames(), diags
}

// mergeSecretConfiguration decodes secret (if set) and merges its keys
// into configuration, so its values are actually sent to Graylog instead
// of being silently dropped. Create always calls this when
// secret_configuration is set (there's no prior state to compare
// against); Update calls it only when secret_configuration_version
// changed (see Update) — both are safe, since omitting an encrypted key
// from the request does not clear it: confirmed empirically (2026-12-11)
// that Graylog preserves an existing encrypted value server-side when a
// PUT's "configuration" doesn't include that key, even though the rest of
// the object is otherwise fully replaced.
func mergeSecretConfiguration(configuration map[string]interface{}, secret jsontypes.Normalized) error {
	if secret.IsNull() || secret.ValueString() == "" {
		return nil
	}

	var secretValues map[string]interface{}
	if err := json.Unmarshal([]byte(secret.ValueString()), &secretValues); err != nil {
		return fmt.Errorf("secret_configuration must be a valid JSON object: %w", err)
	}
	for k, v := range secretValues {
		configuration[k] = v
	}
	return nil
}

// decodeInputConfiguration parses the "configuration" attribute's JSON
// string into the map the Graylog API expects.
func decodeInputConfiguration(raw string) (map[string]interface{}, error) {
	var configuration map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &configuration); err != nil {
		return nil, fmt.Errorf("configuration must be a valid JSON object: %w", err)
	}
	return configuration, nil
}

// staticFieldsDiff is the pure part of Update's static_fields sync (no
// bulk-replace endpoint — see that schema attribute's doc comment): which
// keys to delete (present in old, gone from new), and which to upsert (new,
// or present in both but with a different value). A key present in both
// with the SAME value needs no request at all — audit n°28's finding: this
// used to upsert every key in new unconditionally, one unnecessary POST
// per unchanged key on every Update.
func staticFieldsDiff(oldFields, newFields map[string]string) (toDelete []string, toUpsert map[string]string) {
	for key := range oldFields {
		if _, stillPresent := newFields[key]; !stillPresent {
			toDelete = append(toDelete, key)
		}
	}

	toUpsert = make(map[string]string)
	for key, value := range newFields {
		if oldValue, present := oldFields[key]; present && oldValue == value {
			continue
		}
		toUpsert[key] = value
	}
	return toDelete, toUpsert
}
