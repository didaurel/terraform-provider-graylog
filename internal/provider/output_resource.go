// output_resource.go - Terraform resource for Graylog outputs (see
// internal/client/outputs.go's doc comment for the full empirical basis).
//
// Secrets: unlike inputs, no output type marks any field is_encrypted
// (checked against GET /system/outputs/available on Graylog 7.2.3), and
// the "is_sensitive" attribute is not a reliable signal either — e.g. the
// journaled TCP outputs flag mtls_server_cert (a public certificate) but
// not mtls_client_key (a private key). So the user decides which keys are
// secret by putting them in secret_configuration (WriteOnly), rather than
// the provider inferring it from type metadata like graylog_input does.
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                     = &outputResource{}
	_ resource.ResourceWithConfigure        = &outputResource{}
	_ resource.ResourceWithImportState      = &outputResource{}
	_ resource.ResourceWithConfigValidators = &outputResource{}
	_ resource.ResourceWithModifyPlan       = &outputResource{}
)

// outputResource implements the graylog_output resource
type outputResource struct {
	client *client.GraylogClient
}

// outputResourceModel maps the Terraform schema to Go types
type outputResourceModel struct {
	ID                         types.String         `tfsdk:"id"`
	Title                      types.String         `tfsdk:"title"`
	Type                       types.String         `tfsdk:"type"`
	Configuration              jsontypes.Normalized `tfsdk:"configuration"`
	SecretConfiguration        jsontypes.Normalized `tfsdk:"secret_configuration"`
	SecretConfigurationVersion types.String         `tfsdk:"secret_configuration_version"`
	SecretKeysSet              types.Set            `tfsdk:"secret_keys_set"`
	CreatorUserID              types.String         `tfsdk:"creator_user_id"`
	CreatedAt                  types.String         `tfsdk:"created_at"`
	ContentPack                types.String         `tfsdk:"content_pack"`
}

// NewOutputResource is the constructor called by the provider
func NewOutputResource() resource.Resource {
	return &outputResource{}
}

// Metadata sets the resource type name: "graylog_output"
func (r *outputResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_output"
}

// Schema defines the resource's schema
func (r *outputResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog output (a message forwarding destination — GELF, TCP/UDP, syslog, or an Enterprise type). Attach it to a stream with graylog_stream_output. Importing an output stores its whole configuration in state, secrets included, until the next apply: declare secret keys in secret_configuration and apply right after the import.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned output ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the output",
				Required:    true,
			},
			"type": schema.StringAttribute{
				Description: "Fully qualified Java class name of the output type (e.g. 'org.graylog2.outputs.GelfOutput') — see GET /system/outputs/available on your instance for every type installed, including Enterprise ones",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					// Changing the output type means a fundamentally
					// different configuration shape, same reasoning as
					// graylog_input's "type".
					stringplanmodifier.RequiresReplace(),
				},
			},
			// Graylog rejects unknown keys (ValidationApiError) but does
			// not enforce required ones: an empty configuration is
			// accepted (checked on 7.2.3). Still Sensitive, so
			// existing configurations that carry secrets aren't suddenly
			// shown in plan output — but it IS stored in state, hence
			// secret_configuration below.
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object (use jsonencode(...)). Keys vary entirely by type — see GET /system/outputs/available on your instance for each type's real field names. Graylog rejects unknown keys but does not check that required ones are set. Stored in state (sensitive only hides it from plan output): put secret keys (private keys, passwords, credentials) in secret_configuration instead.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
				Sensitive:   true,
			},
			"secret_configuration": schema.StringAttribute{
				Description: "Secret type-specific configuration keys (e.g. mtls_client_key), as a JSON object merged into configuration when sent to Graylog. WriteOnly: never stored in plan or state (requires Terraform/OpenTofu >= 1.11). Resent on every update. Bump secret_configuration_version to apply a change to its values alone.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"secret_configuration_version": schema.StringAttribute{
				Description: "Arbitrary value; change it to signal that secret_configuration should be re-applied. Required to actually trigger an update when only secret_configuration changes, since a write-only value alone never produces a diff.",
				Optional:    true,
			},
			// Set by Create/Update from what was sent, carried forward by
			// Read: Graylog has no notion of a secret output field to read
			// it back from. No UseStateForUnknown: it changes when a key is
			// added or removed.
			"secret_keys_set": schema.SetAttribute{
				Description: "Keys of secret_configuration this provider sent on the last create/update (never their values). Informational. Graylog has no notion of a secret output field, so this reflects what this resource last sent, not what Graylog reports; null after an import, or for an output created with 0.1.x, until the next apply.",
				ElementType: types.StringType,
				Computed:    true,
			},
			// UseStateForUnknown: creator never changes after creation.
			// Unlike graylog_input (see input_resource.go), verified with
			// two identities (2026-12-21): an output updated by a different
			// user than its creator keeps its original creator_user_id and
			// created_at unchanged.
			"creator_user_id": schema.StringAttribute{
				Description: "ID of the user that created the output (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the output was created at (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"content_pack": schema.StringAttribute{
				Description: "ID of the content pack this output was installed from, if any (always null for outputs managed by this provider)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// ConfigValidators requires secret_configuration_version whenever
// secret_configuration is set: a WriteOnly value never produces a diff by
// itself, so without a version to bump a rotated secret could never be
// applied.
func (r *outputResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.RequiredTogether(
			path.MatchRoot("secret_configuration"),
			path.MatchRoot("secret_configuration_version"),
		),
	}
}

// Configure receives the API client from the provider
func (r *outputResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create creates a new output in Graylog
func (r *outputResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan outputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	configuration, secretKeysSet, diags := outputRequestConfiguration(ctx, plan, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.SecretKeysSet = secretKeysSet

	created, err := r.client.CreateOutput(ctx, plan.Title.ValueString(), plan.Type.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating output",
			fmt.Sprintf("Could not create output %s: %s", plan.Title.ValueString(), err),
		)
		return
	}

	resp.Diagnostics.Append(r.mapOutputToState(created, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current output from Graylog and updates the Terraform state
func (r *outputResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state outputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	output, err := r.client.GetOutput(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading output",
			fmt.Sprintf("Could not read output %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if output == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	diags := r.mapOutputToState(output, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new title/configuration to the API
func (r *outputResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan outputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state outputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	configuration, secretKeysSet, diags := outputRequestConfiguration(ctx, plan, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.SecretKeysSet = secretKeysSet

	updated, err := r.client.UpdateOutput(ctx, state.ID.ValueString(), plan.Title.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating output",
			fmt.Sprintf("Could not update output %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	resp.Diagnostics.Append(r.mapOutputToState(updated, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the output from Graylog
func (r *outputResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state outputResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteOutput(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting output",
			fmt.Sprintf("Could not delete output %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_output.example <id>`.
//
// There is no configuration to filter against at import time, and Graylog
// returns every output field in clear (none is encrypted), so the imported
// state holds the whole configuration, secrets included, until the next
// apply narrows it down to the keys of the configuration attribute.
func (r *outputResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.AddWarning(
		"Imported output configuration may contain secrets",
		"Graylog returns every output configuration field in clear, so the imported state contains all of them, secrets (passwords, private keys) included. "+
			"Declare the secret keys in secret_configuration (not configuration) and run apply: the state then keeps only the keys of configuration.",
	)
}

// ModifyPlan warns when a key is set in both configuration and
// secret_configuration: the secret value wins, and the configuration copy
// is still stored in state, which defeats the point of moving it.
func (r *outputResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}

	// secret_configuration (WriteOnly) only has a real value in Config.
	var config outputResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !isKnownJSON(config.Configuration) {
		return
	}

	var public map[string]interface{}
	if json.Unmarshal([]byte(config.Configuration.ValueString()), &public) != nil {
		return // Create/Update surface decode errors themselves
	}
	for _, k := range duplicateSecretKeys(public, providedSecretKeys(config.SecretConfiguration)) {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("secret_configuration"),
			"Key set in both configuration and secret_configuration",
			fmt.Sprintf("%q is set in both configuration and secret_configuration; the secret_configuration value is sent to Graylog, and the configuration copy is still stored in state — remove it from configuration.", k),
		)
	}
}

// outputRequestConfiguration builds the configuration sent to Graylog:
// the plan's configuration merged with secret_configuration, which must be
// read from Config since the framework nulls WriteOnly values out of the
// plan. The secret is merged on every Create AND Update: no output field
// is encrypted server-side, so nothing guarantees Graylog keeps a key
// omitted from a PUT — resending it is correct whatever the semantics.
// It also returns the secret keys sent, for secret_keys_set.
func outputRequestConfiguration(ctx context.Context, plan outputResourceModel, cfg tfsdk.Config) (map[string]interface{}, types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	noKeys := types.SetNull(types.StringType)

	var configuration map[string]interface{}
	if err := json.Unmarshal([]byte(plan.Configuration.ValueString()), &configuration); err != nil {
		diags.AddError("Invalid configuration", err.Error())
		return nil, noKeys, diags
	}

	var config outputResourceModel
	diags.Append(cfg.Get(ctx, &config)...)
	if diags.HasError() {
		return nil, noKeys, diags
	}
	if err := mergeSecret(configuration, config.SecretConfiguration, "secret_configuration"); err != nil {
		diags.AddError("Invalid secret_configuration", err.Error())
		return nil, noKeys, diags
	}
	keys, keysDiags := secretConfigKeysSet(ctx, config.SecretConfiguration)
	diags.Append(keysDiags...)
	return configuration, keys, diags
}

// mapOutputToState maps API response fields to the Terraform state model.
// secret_configuration never reaches state: the framework nulls WriteOnly
// values, and the configuration filter below drops its keys from the API
// response since they aren't in the user's configuration (the reference).
func (r *outputResource) mapOutputToState(output *client.Output, model *outputResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(output.ID)
	model.Title = types.StringValue(output.Title)
	model.Type = types.StringValue(output.Type)
	model.CreatorUserID = types.StringValue(output.CreatorUserID)
	model.CreatedAt = types.StringValue(normalizeTimestamp(output.CreatedAt))

	if output.ContentPack == nil {
		model.ContentPack = types.StringNull()
	} else {
		model.ContentPack = types.StringValue(*output.ContentPack)
	}

	// The plan (Create/Update) or prior state (Read) is the reference:
	// keep only the keys the user wrote, so server-side defaults Graylog
	// may echo back don't cause an "inconsistent result after apply" or a
	// permanent diff (see config_filter.go). On import there's no
	// reference yet, so every non-null key is kept.
	filtered := filterToReference(output.Configuration, model.Configuration, func() (map[string]bool, bool) {
		return nonNullKeys(output.Configuration), true
	})

	configJSON, err := json.Marshal(filtered)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}
