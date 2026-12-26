// user_token_resource.go - Terraform resource for Graylog user API tokens
//
// Graylog's token API only supports generate (POST) and revoke (DELETE) —
// there is no update/renew endpoint (confirmed against the server's own
// Swagger metadata at /api/api-docs/users). Every attribute that could
// plausibly change is therefore RequiresReplace: "renewing" a token in
// Terraform terms means destroy+recreate (revoke the old secret, generate
// a new one), the same idiom used by random_password/random_id's
// "keepers" map for the identical create-or-destroy-only constraint.
//
// The raw secret is returned exactly once, in the generate response, and
// Graylog never exposes it again afterward (not even to the user that
// created it). Because of that, this resource deliberately does NOT
// support `terraform import` — an imported token would permanently read
// back with a null secret, which defeats the point of the resource (the
// only thing you could do with it is delete it). Same reasoning AWS's own
// aws_iam_access_key resource uses for the identical constraint.
package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// isoDurationShapePattern matches the overall shape of an ISO-8601 duration
// (e.g. "P90D", "P1Y2M3D", "PT12H") but, since Go's RE2 engine has no
// lookahead, can't by itself reject a bare "P"/"PT" with zero components —
// isoDurationHasDigitPattern (used alongside it) closes that gap.
var isoDurationShapePattern = regexp.MustCompile(`^P(\d+Y)?(\d+M)?(\d+W)?(\d+D)?(T(\d+H)?(\d+M)?(\d+S)?)?$`)
var isoDurationHasDigitPattern = regexp.MustCompile(`\d`)

// Compile-time interface checks
var (
	_ resource.Resource              = &userTokenResource{}
	_ resource.ResourceWithConfigure = &userTokenResource{}
)

// userTokenResource implements the graylog_user_token resource
type userTokenResource struct {
	client *client.GraylogClient
}

// userTokenResourceModel maps the Terraform schema to Go types.
type userTokenResourceModel struct {
	ID         types.String `tfsdk:"id"`
	UserID     types.String `tfsdk:"user_id"`
	Name       types.String `tfsdk:"name"`
	TokenTTL   types.String `tfsdk:"token_ttl"`
	Token      types.String `tfsdk:"token"`
	LastAccess types.String `tfsdk:"last_access"`
	CreatedAt  types.String `tfsdk:"created_at"`
	ExpiresAt  types.String `tfsdk:"expires_at"`
	Keepers    types.Map    `tfsdk:"keepers"`
}

// NewUserTokenResource is the constructor called by the provider
func NewUserTokenResource() resource.Resource {
	return &userTokenResource{}
}

// Metadata sets the resource type name: "graylog_user_token"
func (r *userTokenResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_token"
}

// Schema defines the attributes available in the .tf file.
func (r *userTokenResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog user API token. Graylog has no update/renew endpoint for tokens: " +
			"use the `keepers` attribute to force a rotation (destroy + recreate) when needed. " +
			"The token's value is stored in the state: for a token needed only during a Terraform run, use the ephemeral graylog_user_token instead.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned token ID",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// There is no endpoint to list a user's tokens without their ID
			// (the GET/POST/DELETE token endpoints all take userId, not
			// username), so this resource requires the ID directly rather
			// than resolving it from a username internally.
			"user_id": schema.StringAttribute{
				Description: "Server-assigned ID of the user this token belongs to (see graylog_user's 'id' attribute)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Description: "Descriptive name for the token (e.g. 'cronjob')",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			// Optional: if left unset, Graylog applies its own default
			// (30 days, observed empirically). ISO-8601 duration format
			// (e.g. "P90D", "P365D") — confirmed via the server's own
			// Swagger model for the generate-token request body.
			"token_ttl": schema.StringAttribute{
				Description: "Token time-to-live as an ISO-8601 duration (e.g. 'P90D'). Defaults to Graylog's own default (30 days) when unset.",
				Optional:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(isoDurationShapePattern, "must be an ISO-8601 duration, e.g. 'P90D', 'P1Y2M3D', 'PT12H'"),
					stringvalidator.RegexMatches(isoDurationHasDigitPattern, "must contain at least one numeric component"),
				},
			},
			// Sensitive and write-once: Graylog returns the raw secret only
			// in the generate response, never again afterward. Read never
			// overwrites it, so it stays whatever Create set — or null,
			// for a resource brought in via `terraform import`.
			"token": schema.StringAttribute{
				Description: "The token's secret value. Only available right after creation; Graylog never returns it again. This resource does not support `terraform import` for this reason.",
				Computed:    true,
				Sensitive:   true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_access": schema.StringAttribute{
				Description: "Timestamp of the last time the token was used (computed by Graylog)",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the token was created at (computed by Graylog)",
				Computed:    true,
			},
			"expires_at": schema.StringAttribute{
				Description: "Timestamp the token expires at (computed by Graylog)",
				Computed:    true,
			},
			// Arbitrary map the user can change to force a rotation: since
			// every other attribute is already RequiresReplace, this just
			// gives a dedicated, self-documenting trigger for "renew this
			// token" without having to touch name/user_id/token_ttl. Same
			// idiom as random_password/random_id's "keepers".
			"keepers": schema.MapAttribute{
				Description: "Arbitrary key/value pairs. Changing any value forces the token to be revoked and regenerated (Graylog has no in-place renew).",
				Optional:    true,
				ElementType: types.StringType,
				PlanModifiers: []planmodifier.Map{
					mapplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (r *userTokenResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create generates a new token and fetches its created_at/expires_at
// (not present in the generate response itself) via a follow-up list call.
func (r *userTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userTokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	userID := plan.UserID.ValueString()

	created, err := r.client.GenerateToken(ctx, userID, plan.Name.ValueString(), plan.TokenTTL.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating user token",
			fmt.Sprintf("Could not create token %s for user %s: %s", plan.Name.ValueString(), userID, err),
		)
		return
	}

	// Persist what we already have immediately. If the follow-up lookup
	// below fails, Graylog still has the token even though we couldn't
	// confirm created_at/expires_at yet — losing this write would leave
	// an orphaned secret Terraform no longer knows about, with no way to
	// recover it (this resource doesn't support import).
	//
	// last_access/created_at/expires_at are Computed-only, so they're
	// still Unknown in plan at this point (nothing has set them yet) — a
	// state written with Unknown values is invalid and gets rejected by
	// Terraform/OpenTofu ("Provider returned invalid result object after
	// apply"), which would defeat the whole point of this early write if
	// the follow-up lookup below then failed. Null them explicitly; the
	// normal path overwrites them via mapTokenToState just below, and a
	// failed lookup leaves them null until the next Read fills them in.
	plan.LastAccess = types.StringNull()
	plan.CreatedAt = types.StringNull()
	plan.ExpiresAt = types.StringNull()
	plan.ID = types.StringValue(created.ID)
	plan.Name = types.StringValue(created.Name)
	plan.Token = types.StringValue(created.Secret)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The generate response doesn't include created_at/expires_at, so fetch
	// them from the list. A failure here is not fatal: the token is
	// already safely in state above, and the next Read will fill these in.
	listed, err := r.client.GetToken(ctx, userID, created.ID)
	if err != nil {
		resp.Diagnostics.AddWarning(
			"Could not read back created token's metadata",
			fmt.Sprintf("Token %s was created successfully for user %s, but fetching its created_at/expires_at failed: %s. These will be filled in on the next read.", created.ID, userID, err),
		)
		return
	}
	if listed == nil {
		resp.Diagnostics.AddWarning(
			"Created token not found in list",
			fmt.Sprintf("Token %s was created for user %s but could not be found in its token list immediately afterward. This should resolve on the next read.", created.ID, userID),
		)
		return
	}

	r.mapTokenToState(listed, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read fetches the current token metadata from Graylog. The secret itself
// is never re-fetched — it stays whatever is already in state.
func (r *userTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userTokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	token, err := r.client.GetToken(ctx, state.UserID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading user token",
			fmt.Sprintf("Could not read token %s for user %s: %s", state.ID.ValueString(), state.UserID.ValueString(), err),
		)
		return
	}

	// If the token was revoked outside Terraform, remove it from state
	if token == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapTokenToState(token, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is unreachable in practice: every attribute that affects the
// token's identity is RequiresReplace, so Terraform always plans a
// destroy+recreate instead of calling Update. Implemented defensively
// to satisfy the resource.Resource interface.
func (r *userTokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan userTokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state userTokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Nothing to send to the API: no attribute reaches here without having
	// forced a replace. Carry forward the values Graylog computed.
	plan.ID = state.ID
	plan.Token = state.Token
	plan.LastAccess = state.LastAccess
	plan.CreatedAt = state.CreatedAt
	plan.ExpiresAt = state.ExpiresAt

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete revokes the token
func (r *userTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userTokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.RevokeToken(ctx, state.UserID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting user token",
			fmt.Sprintf("Could not delete token %s for user %s: %s", state.ID.ValueString(), state.UserID.ValueString(), err),
		)
	}
}

// mapTokenToState maps API response fields to the Terraform state model.
// It never touches model.Token: the secret is set once at Create and
// otherwise comes along for the ride, exactly as it already is in state.
func (r *userTokenResource) mapTokenToState(token *client.Token, model *userTokenResourceModel) {
	model.ID = types.StringValue(token.ID)
	model.Name = types.StringValue(token.Name)
	model.LastAccess = types.StringValue(normalizeTimestamp(token.LastAccess))
	model.CreatedAt = types.StringValue(normalizeTimestamp(token.CreatedAt))
	model.ExpiresAt = types.StringValue(normalizeTimestamp(token.ExpiresAt))
}
