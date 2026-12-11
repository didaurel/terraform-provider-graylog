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

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                = &inputResource{}
	_ resource.ResourceWithConfigure   = &inputResource{}
	_ resource.ResourceWithImportState = &inputResource{}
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
				Description: "Secret/encrypted input-type-specific configuration keys (e.g. GELF TCP's tls_key_password), as a JSON object. WriteOnly: never stored in plan or state. Bump secret_configuration_version to apply a change.",
				CustomType:  jsontypes.NormalizedType{},
				Optional:    true,
				WriteOnly:   true,
				Sensitive:   true,
			},
			"secret_configuration_version": schema.StringAttribute{
				Description: "Arbitrary value; change it to signal that secret_configuration should be re-applied. Required to actually trigger an update when only secret_configuration changes, since a write-only value alone never produces a diff.",
				Optional:    true,
			},
			// UseStateForUnknown: creator never changes after creation.
			"creator_user_id": schema.StringAttribute{
				Description: "ID of the user that created the input (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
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
		},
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

	diags := r.mapInputToState(ctx, created, &plan)
	resp.Diagnostics.Append(diags...)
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

	diags := r.mapInputToState(ctx, input, &state)
	resp.Diagnostics.Append(diags...)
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
	if err := mergeSecretConfiguration(configuration, config.SecretConfiguration); err != nil {
		resp.Diagnostics.AddError("Invalid secret_configuration", err.Error())
		return
	}

	updated, err := r.client.UpdateInput(ctx, state.ID.ValueString(), plan.Title.ValueString(), plan.Type.ValueString(), configuration)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating input",
			fmt.Sprintf("Could not update input %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	diags := r.mapInputToState(ctx, updated, &plan)
	resp.Diagnostics.Append(diags...)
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

// mapInputToState maps API response fields to the Terraform state model.
// secret_configuration/secret_configuration_version are intentionally
// untouched: the framework already handles nulling secret_configuration
// out of state on its own (WriteOnly), and the version is a normal
// attribute that round-trips from plan automatically.
func (r *inputResource) mapInputToState(ctx context.Context, input *client.Input, model *inputResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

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

	configJSON, err := json.Marshal(public)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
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
// into configuration. Graylog's PUT/POST replace the whole configuration
// object (not a partial patch), so the secret keys must be included in
// every Create/Update request regardless of whether
// secret_configuration_version actually changed this time.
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
