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
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Type          types.String         `tfsdk:"type"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
	CreatorUserID types.String         `tfsdk:"creator_user_id"`
	CreatedAt     types.String         `tfsdk:"created_at"`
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
				Description: "Input-type-specific configuration, as a JSON object (use jsonencode(...)). Keys vary entirely by input type — see Graylog's input documentation for the type you're using.",
				CustomType:  jsontypes.NormalizedType{},
				Required:    true,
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

// Create decodes the configuration JSON and calls the API to create the input
func (r *inputResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan inputResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	configuration, err := decodeInputConfiguration(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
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

	diags := r.mapInputToState(created, &plan)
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

	diags := r.mapInputToState(input, &state)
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

	configuration, err := decodeInputConfiguration(plan.Configuration.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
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

	diags := r.mapInputToState(updated, &plan)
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
func (r *inputResource) mapInputToState(input *client.Input, model *inputResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(input.ID)
	model.Title = types.StringValue(input.Title)
	model.Type = types.StringValue(input.Type)
	model.CreatorUserID = types.StringValue(input.CreatorUserID)
	model.CreatedAt = types.StringValue(normalizeTimestamp(input.CreatedAt))

	// Secret fields (is_encrypted: true in /system/inputs/types/{type},
	// e.g. GELF TCP's tls_key_password) never come back as the plaintext
	// the user configured — confirmed empirically: Graylog returns
	// {"encrypted_value": "...", "salt": "..."}, and the salt differs on
	// every re-encryption even when the underlying secret is unchanged.
	// Left as-is, this would show a permanent diff (or force a pointless
	// Update) on every plan. model.Configuration still holds whatever was
	// already intended for this apply at this point — the plan's value in
	// Create/Update, the prior state's in Read — so it's the right
	// fallback for any key Graylog returns in its encrypted shape.
	attributes := input.Attributes
	if !model.Configuration.IsNull() && !model.Configuration.IsUnknown() {
		var currentConfig map[string]interface{}
		if err := json.Unmarshal([]byte(model.Configuration.ValueString()), &currentConfig); err == nil {
			attributes = preserveEncryptedConfigValues(input.Attributes, currentConfig)
		}
	}

	configJSON, err := json.Marshal(attributes)
	if err != nil {
		diags.AddError("Error encoding configuration", err.Error())
		return diags
	}
	model.Configuration = jsontypes.NewNormalizedValue(string(configJSON))
	return diags
}

// isEncryptedFieldValue reports whether v looks like Graylog's
// encrypted-field representation (see mapInputToState's doc comment).
//
// Graylog uses at least two different shapes for the same field depending
// on which endpoint returns it — confirmed empirically: GET /system/inputs
// (list) returns {"encrypted_value": "...", "salt": "..."}, but
// GET /system/inputs/{id} (single — what CreateInput/Read actually use)
// returns {"is_set": true} instead. Both are treated as the marker.
func isEncryptedFieldValue(v interface{}) bool {
	m, ok := v.(map[string]interface{})
	if !ok {
		return false
	}
	if _, ok := m["encrypted_value"]; ok {
		return true
	}
	_, ok = m["is_set"]
	return ok
}

// preserveEncryptedConfigValues replaces any encrypted-field value in
// apiAttributes with the corresponding value from currentConfig, so secret
// fields never show a permanent diff between what the user configured and
// the opaque blob Graylog returns. A key with no corresponding entry in
// currentConfig (e.g. right after `terraform import`, which has nothing to
// fall back to) is left as Graylog returned it — a known limitation for
// secret fields on a freshly imported input.
func preserveEncryptedConfigValues(apiAttributes, currentConfig map[string]interface{}) map[string]interface{} {
	result := make(map[string]interface{}, len(apiAttributes))
	for k, v := range apiAttributes {
		if isEncryptedFieldValue(v) {
			if existing, ok := currentConfig[k]; ok {
				result[k] = existing
				continue
			}
		}
		result[k] = v
	}
	return result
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
