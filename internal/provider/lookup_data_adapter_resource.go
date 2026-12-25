// lookup_data_adapter_resource.go - Terraform resource for Graylog lookup
// table data adapters (see internal/client/lookup_data_adapters.go's doc
// comment for the full empirical basis).
//
// secret_configuration/secret_configuration_version/secret_keys_set follow
// the same WriteOnly idiom as graylog_event_notification's identically-named
// attributes, with one real difference: Graylog has no is_encrypted-style
// metadata for adapter config at all (see client.DataAdapter's doc comment),
// so there's no per-type registry of which keys are secret (an
// event_notification-style ModifyPlan check for "a secret in the wrong
// attribute" isn't possible here) and no server-side {"is_set": true} signal
// to compute secret_keys_set FROM — it's derived purely from what this
// provider itself last sent in secret_configuration, carried forward in
// state, not refreshed from Graylog's response on a plain Read (Graylog
// echoes the real value back in plain text; there is no masking to read
// instead). Because secret keys are never written into the "configuration"
// attribute itself (only merged into the wire request, separately),
// mapDataAdapterToState's filterToReference call already excludes them from
// state on every Read -- see config_filter.go's top comment -- EXCEPT on
// `terraform import`'s first Read, which has no reference to filter against
// and falls back to nonNullKeys(full), including any secret still in
// Graylog's response at that point. This is a real, accepted gap (see the
// schema's secret_configuration description) but strictly no worse than this
// resource's pre-existing behavior (every key, secret or not, always landed
// in state) -- it's closed the next time this resource is applied with the
// real secret keys declared in secret_configuration.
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                     = &lookupDataAdapterResource{}
	_ resource.ResourceWithConfigure        = &lookupDataAdapterResource{}
	_ resource.ResourceWithImportState      = &lookupDataAdapterResource{}
	_ resource.ResourceWithUpgradeState     = &lookupDataAdapterResource{}
	_ resource.ResourceWithModifyPlan       = &lookupDataAdapterResource{}
	_ resource.ResourceWithConfigValidators = &lookupDataAdapterResource{}
)

// lookupDataAdapterResource implements the graylog_lookup_data_adapter resource
type lookupDataAdapterResource struct {
	client *client.GraylogClient
}

// lookupDataAdapterResourceModel maps the Terraform schema to Go types
type lookupDataAdapterResourceModel struct {
	ID                         types.String         `tfsdk:"id"`
	Title                      types.String         `tfsdk:"title"`
	Description                types.String         `tfsdk:"description"`
	Name                       types.String         `tfsdk:"name"`
	CustomErrorTTLEnabled      types.Bool           `tfsdk:"custom_error_ttl_enabled"`
	CustomErrorTTL             types.Int64          `tfsdk:"custom_error_ttl"`
	CustomErrorTTLUnit         types.String         `tfsdk:"custom_error_ttl_unit"`
	ContentPack                types.String         `tfsdk:"content_pack"`
	Configuration              jsontypes.Normalized `tfsdk:"configuration"`
	SecretConfiguration        jsontypes.Normalized `tfsdk:"secret_configuration"`
	SecretConfigurationVersion types.String         `tfsdk:"secret_configuration_version"`
	SecretKeysSet              types.Set            `tfsdk:"secret_keys_set"`
}

// NewLookupDataAdapterResource is the constructor called by the provider
func NewLookupDataAdapterResource() resource.Resource {
	return &lookupDataAdapterResource{}
}

// Metadata sets the resource type name: "graylog_lookup_data_adapter"
func (r *lookupDataAdapterResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lookup_data_adapter"
}

// Schema defines the resource's schema
func (r *lookupDataAdapterResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 (0.2.0): attribute renames, see UpgradeState.
		Version:     1,
		Description: "Manages a Graylog lookup table data adapter (the data source side of a lookup table — see graylog_lookup_table)",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned data adapter ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the data adapter",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the data adapter",
				Required:    true,
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the data adapter, referenced by graylog_lookup_table's data_adapter_id (via this resource's id, not this name)",
				Required:    true,
			},
			"custom_error_ttl_enabled": schema.BoolAttribute{
				Description: "Whether to cache failed lookups for a custom duration (custom_error_ttl/custom_error_ttl_unit) instead of Graylog's default. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"custom_error_ttl": schema.Int64Attribute{
				Description: "Duration to cache failed lookups for, when custom_error_ttl_enabled is true (paired with custom_error_ttl_unit)",
				Optional:    true,
			},
			"custom_error_ttl_unit": schema.StringAttribute{
				Description: "Unit for custom_error_ttl (e.g. 'SECONDS', 'MINUTES')",
				Optional:    true,
			},
			// Always null for data adapters created through this API — only
			// set for ones installed via a Graylog content pack (same
			// reasoning as graylog_grok_pattern's content_pack).
			"content_pack": schema.StringAttribute{
				Description: "ID of the content pack this data adapter was installed from, if any (always null for data adapters managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// Config shape varies entirely by adapter type (csvfile,
			// httpjsonpath, dns, whois, ...) — see GET
			// /system/lookup/types/adapters for each type's default_config,
			// the authoritative source for real (snake_case) field names;
			// Graylog's own validation-error messages use misleading
			// camelCase. Still marked Sensitive even with secret_configuration
			// available: nothing enforces a secret actually ends up there
			// instead of here.
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object (use jsonencode(...)), including \"type\" (e.g. \"csvfile\"), EXCLUDING any secret/credential field — put those in secret_configuration instead. Keys vary entirely by type, and some are required while others are optional with a Graylog-side default — an omitted required key fails with a clear \"Missing required properties\" error at apply time. See GET /system/lookup/types/adapters on your instance for each type's real field names and defaults. Marked sensitive since some types' config carries credentials with no reliable way to tell which from this attribute alone.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
				Sensitive:   true,
			},
			// WriteOnly, same idiom as graylog_event_notification's
			// secret_configuration — see this file's top comment for the one real
			// difference (no per-type secret-key registry, no server-side
			// is_set signal, and the import-time gap that implies).
			"secret_configuration": schema.StringAttribute{
				Description: "Secret/credential config keys for this adapter type (e.g. an API key or bind password), as a JSON object. WriteOnly: never stored in plan or state. Graylog has no server-side notion of \"secret\" for this resource — nothing stops you from putting these keys in configuration instead, but they would then be stored in plaintext in state, which secret_configuration exists to avoid. Resent on every update as long as it should stay set — this is a full-replace PUT, so omitting it here clears it in Graylog, it is not preserved (see client.DataAdapter's doc comment). A key set here must not also appear in configuration. Known gap: a `terraform import` of a pre-existing adapter pulls its current config, secret keys included, into state on that one first Read (no reference yet to filter against) — apply this resource with the real secret keys declared here afterward to clear that from state.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"secret_configuration_version": schema.StringAttribute{
				Description: "Arbitrary value; bump it to signal that secret_configuration should be re-applied after a plan where it's otherwise unchanged. Required to trigger an update when only secret_configuration's value changes, since a write-only value alone never produces a diff.",
				Optional:    true,
			},
			// Computed, but NOT refreshed from Graylog's response on a
			// plain Read (there is nothing to refresh it FROM — see this
			// file's top comment): it's set by Create/Update from whatever
			// secret_configuration contained for that apply, and simply carried
			// forward by Read. Deliberately no UseStateForUnknown, same
			// reasoning as graylog_event_notification's secret_keys_set:
			// this set DOES change across an Update that adds/removes a
			// secret key, and forcing the planned value to match prior
			// state would make the framework reject that real change as
			// "Provider produced inconsistent result after apply".
			"secret_keys_set": schema.SetAttribute{
				Description: "Secret config keys this provider has set on the Graylog side so far (never their values) — informational, used by ModifyPlan's clearing warning. Reflects what this resource itself last sent, not anything Graylog reports back (see secret_configuration's description).",
				ElementType: types.StringType,
				Computed:    true,
			},
		},
	}
}

// ConfigValidators requires secret_configuration_version whenever
// secret_configuration is set — same reasoning as
// graylog_input/graylog_event_notification.
func (r *lookupDataAdapterResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.RequiredTogether(
			path.MatchRoot("secret_configuration"),
			path.MatchRoot("secret_configuration_version"),
		),
	}
}

// Configure receives the API client from the provider
func (r *lookupDataAdapterResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new data adapter in Graylog
func (r *lookupDataAdapterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// secret_configuration is WriteOnly: the framework nulls it out of Plan (and
	// State) automatically, so the real value for this apply must come
	// from Config instead — same reasoning as graylog_event_notification's
	// Create.
	var config lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	adapter, err := r.buildDataAdapter(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	if err := mergeSecret(adapter.Config, config.SecretConfiguration, "secret_configuration"); err != nil {
		resp.Diagnostics.AddError("Invalid secret_configuration", err.Error())
		return
	}

	created, err := r.client.CreateDataAdapter(ctx, adapter)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating data adapter",
			fmt.Sprintf("Could not create data adapter %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	diags := r.mapDataAdapterToState(created, &plan)
	resp.Diagnostics.Append(diags...)
	secretKeysSet, diags2 := secretConfigKeysSet(ctx, config.SecretConfiguration)
	resp.Diagnostics.Append(diags2...)
	plan.SecretKeysSet = secretKeysSet
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read syncs the Terraform state with the actual state in Graylog.
// state.SecretKeysSet is left untouched — see this file's top comment for
// why there's nothing to refresh it from.
func (r *lookupDataAdapterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	adapter, err := r.client.GetDataAdapter(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading data adapter",
			fmt.Sprintf("Could not read data adapter %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if adapter == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := r.mapDataAdapterToState(adapter, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API. Full replace: config
// (plus secret_configuration, merged in) must include every required key for
// the adapter's type on every update, and secret_configuration must be resent
// on every update for as long as it should stay set — see client.DataAdapter
// and this file's top comment.
func (r *lookupDataAdapterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// See Create: secret_configuration must come from Config, not Plan.
	var config lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	adapter, err := r.buildDataAdapter(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	if err := mergeSecret(adapter.Config, config.SecretConfiguration, "secret_configuration"); err != nil {
		resp.Diagnostics.AddError("Invalid secret_configuration", err.Error())
		return
	}
	// Graylog's PUT requires the body's "id" to match the URL path
	// (confirmed via a real 400 "URL parameter ... does not match
	// parameter in request body" — same requirement as graylog_index_set).
	adapter.ID = state.ID.ValueString()

	updated, err := r.client.UpdateDataAdapter(ctx, state.ID.ValueString(), adapter)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating data adapter",
			fmt.Sprintf("Could not update data adapter %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := r.mapDataAdapterToState(updated, &plan)
	resp.Diagnostics.Append(diags...)
	secretKeysSet, diags2 := secretConfigKeysSet(ctx, config.SecretConfiguration)
	resp.Diagnostics.Append(diags2...)
	plan.SecretKeysSet = secretKeysSet
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the data adapter from Graylog. Fails with a clear
// Graylog error if a graylog_lookup_table still references it — Terraform's
// own dependency graph normally destroys the table first.
func (r *lookupDataAdapterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteDataAdapter(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting data adapter",
			fmt.Sprintf("Could not delete data adapter %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_lookup_data_adapter.example <id>`
func (r *lookupDataAdapterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ModifyPlan runs two independent checks:
//
//  1. A key set in both configuration and secret_configuration, checked on
//     every plan including Create — NOT just a cosmetic "which value wins"
//     question like graylog_event_notification's identical-looking check (a
//     warning there): here, mergeSecret sends secret_configuration's value to
//     Graylog, but since the key is ALSO present in config (and therefore in
//     the reference filterToReference filters against — see this file's top
//     comment), the live value Graylog echoes back for that key — the real
//     secret, in plain text — lands right back in config's own state value.
//     There's no per-type secret-key metadata to exclude it unconditionally
//     the way graylog_event_notification does, so this is a hard error, not a
//     warning.
//  2. A secret this resource is about to silently clear on an actual
//     Update, reusing secretsToBeCleared as-is from
//     event_notification_resource.go.
func (r *lookupDataAdapterResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Destroy: nothing to validate.
	if req.Plan.Raw.IsNull() {
		return
	}

	var config lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// secret_configuration being Unknown (e.g. derived from a resource not yet
	// applied) is treated the same as "nothing provided" by
	// providedSecretKeys, which would make the clearing warning
	// below fire for a secret that's about to be resent once the value
	// resolves — audit n°29's finding. Skip both checks; ModifyPlan runs
	// again with the real value at apply time (Terraform re-plans once
	// dependencies resolve), not on some separate future "plan".
	if config.SecretConfiguration.IsUnknown() {
		return
	}

	provided := providedSecretKeys(config.SecretConfiguration)

	if !config.Configuration.IsUnknown() && !config.Configuration.IsNull() {
		if public, err := decodeDataAdapterConfig(config.Configuration.ValueString()); err == nil {
			for _, k := range duplicateSecretKeys(public, provided) {
				resp.Diagnostics.AddAttributeError(
					path.Root("secret_configuration"),
					"Key set in both configuration and secret_configuration",
					fmt.Sprintf(
						"%q is set in both configuration and secret_configuration; the secret_configuration value is sent to Graylog, but since %q is also in configuration, it stays in state too once Graylog echoes it back (there's no per-type secret-key metadata to exclude it, unlike graylog_event_notification) — defeating the point of secret_configuration. Remove it from configuration.",
						k, k,
					),
				)
			}
		}
		// A decode error here is surfaced by Create/Update themselves.
	}

	// Secret-clearing warning only applies to a real Update: a no-op plan
	// (nothing changing) won't call Update at all, and Create has no
	// prior state to compare against — same reasoning as
	// graylog_event_notification's ModifyPlan.
	if req.State.Raw.IsNull() || req.Plan.Raw.Equal(req.State.Raw) {
		return
	}

	var state lookupDataAdapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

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
				"%q was previously set via secret_configuration but isn't provided in secret_configuration for this apply; this is a full-replace update, so it will be cleared. Include it in secret_configuration (with a bumped secret_configuration_version) if it should stay set.",
				k,
			),
		)
	}
}

// buildDataAdapter converts the plan into the API struct. The returned
// Config holds only the public "configuration" attribute's keys — callers
// merge secret_configuration into it separately (mergeSecret,
// secret_config.go) before sending it to the API.
func (r *lookupDataAdapterResource) buildDataAdapter(plan *lookupDataAdapterResourceModel) (*client.DataAdapter, error) {
	config, err := decodeDataAdapterConfig(plan.Configuration.ValueString())
	if err != nil {
		return nil, err
	}

	adapter := &client.DataAdapter{
		Title:                 plan.Title.ValueString(),
		Description:           plan.Description.ValueString(),
		Name:                  plan.Name.ValueString(),
		CustomErrorTTLEnabled: plan.CustomErrorTTLEnabled.ValueBool(),
		Config:                config,
	}
	if !plan.CustomErrorTTL.IsNull() {
		v := plan.CustomErrorTTL.ValueInt64()
		adapter.CustomErrorTTL = &v
	}
	if !plan.CustomErrorTTLUnit.IsNull() {
		v := plan.CustomErrorTTLUnit.ValueString()
		adapter.CustomErrorTTLUnit = &v
	}
	return adapter, nil
}

// mapDataAdapterToState maps API response fields to the Terraform state
// model. config is filtered down to the reference's own keys (see
// config_filter.go's top comment) — this is also what keeps a secret key
// (never part of the reference, since it's only ever merged into the wire
// request, not into model.Configuration) out of state on every Read except
// import's first one — see this file's top comment. model.SecretKeysSet is
// intentionally untouched here; callers that need to set it do so
// themselves (Create/Update only).
func (r *lookupDataAdapterResource) mapDataAdapterToState(adapter *client.DataAdapter, model *lookupDataAdapterResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	reference := model.Configuration // captured before being overwritten below

	model.ID = types.StringValue(adapter.ID)
	model.Title = types.StringValue(adapter.Title)
	model.Description = types.StringValue(adapter.Description)
	model.Name = types.StringValue(adapter.Name)
	model.CustomErrorTTLEnabled = types.BoolValue(adapter.CustomErrorTTLEnabled)

	if adapter.CustomErrorTTL == nil {
		model.CustomErrorTTL = types.Int64Null()
	} else {
		model.CustomErrorTTL = types.Int64Value(*adapter.CustomErrorTTL)
	}
	if adapter.CustomErrorTTLUnit == nil {
		model.CustomErrorTTLUnit = types.StringNull()
	} else {
		model.CustomErrorTTLUnit = types.StringValue(*adapter.CustomErrorTTLUnit)
	}
	if adapter.ContentPack == nil {
		model.ContentPack = types.StringNull()
	} else {
		model.ContentPack = types.StringValue(*adapter.ContentPack)
	}

	filtered := filterToReference(adapter.Config, reference, func() (map[string]bool, bool) {
		return nonNullKeys(adapter.Config), true
	})

	configJSON, err := json.Marshal(filtered)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}

// decodeDataAdapterConfig parses the "configuration"/"secret_configuration"
// attributes' JSON string into the map the Graylog API expects.
func decodeDataAdapterConfig(raw string) (map[string]interface{}, error) {
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, fmt.Errorf("configuration must be a valid JSON object: %w", err)
	}
	return decoded, nil
}

// UpgradeState migrates a 0.1.x (version 0) state: see state_upgrade.go.
func (r *lookupDataAdapterResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: rawStateUpgrader(r, renameAttributes(v0SecretConfigRenames)),
	}
}
