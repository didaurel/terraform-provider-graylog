// user_token_ephemeral_resource.go - ephemeral graylog_user_token
//
// The ephemeral counterpart of the graylog_user_token resource: Open
// generates a token, Close revokes it, and Terraform never stores the
// value in the plan or the state. Terraform opens it in each phase that
// needs the value (plan, then apply) and closes it at the end of that
// phase, so every run creates and revokes its own token. Meant for a
// token used during the run only (a write-only argument, another
// provider's configuration); a token used outside Terraform needs the
// resource.
//
// token_ttl defaults to one hour, not Graylog's 30 days: if Terraform
// dies before calling Close, the orphaned token expires on its own.
// There's no Renew: Graylog has no endpoint to extend a token.
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// defaultEphemeralTokenTTL is the token_ttl used when none is set.
const defaultEphemeralTokenTTL = "PT1H"

// ephemeralTokenPrivateKey is the private state key under which Open
// leaves Close what it needs to revoke the token: Close gets no
// configuration, only this private state.
const ephemeralTokenPrivateKey = "token"

var (
	_ ephemeral.EphemeralResource              = &userTokenEphemeralResource{}
	_ ephemeral.EphemeralResourceWithConfigure = &userTokenEphemeralResource{}
	_ ephemeral.EphemeralResourceWithClose     = &userTokenEphemeralResource{}
)

type userTokenEphemeralResource struct {
	client *client.GraylogClient
}

type userTokenEphemeralResourceModel struct {
	UserID    types.String `tfsdk:"user_id"`
	Name      types.String `tfsdk:"name"`
	TokenTTL  types.String `tfsdk:"token_ttl"`
	ID        types.String `tfsdk:"id"`
	Token     types.String `tfsdk:"token"`
	ExpiresAt types.String `tfsdk:"expires_at"`
}

// ephemeralTokenPrivate is what Open stores for Close.
type ephemeralTokenPrivate struct {
	UserID  string `json:"user_id"`
	TokenID string `json:"token_id"`
}

func NewUserTokenEphemeralResource() ephemeral.EphemeralResource {
	return &userTokenEphemeralResource{}
}

func (r *userTokenEphemeralResource) Metadata(ctx context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_token"
}

func (r *userTokenEphemeralResource) Schema(ctx context.Context, req ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A Graylog user API token that exists only for the duration of a Terraform run: generated when Terraform needs its value, " +
			"revoked at the end of the plan or apply, and never stored in the plan or the state. Each run creates and revokes its own token. " +
			"Use it to pass a token to a write-only argument or to another provider's configuration; for a token used outside Terraform, use the graylog_user_token resource. " +
			"Requires Terraform or OpenTofu 1.11 or later. " +
			"With OpenTofu 1.11, the plan still lists the ephemeral resource, so tools reading the plan in JSON may report a change; OpenTofu 1.12 no longer does.",
		Attributes: map[string]schema.Attribute{
			"user_id": schema.StringAttribute{
				Description: "Server-assigned ID of the user the token belongs to (see graylog_user's 'id' attribute). The token has this user's permissions.",
				Required:    true,
			},
			"name": schema.StringAttribute{
				Description: "Name of the token, as shown in Graylog (for example in the audit log). Graylog doesn't require it to be unique.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"token_ttl": schema.StringAttribute{
				Description: "Token time-to-live as an ISO-8601 duration. Defaults to 'PT1H' (one hour), so a token Terraform couldn't revoke (for example after a crash) expires on its own.",
				Optional:    true,
				Computed:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(isoDurationShapePattern, "must be an ISO-8601 duration, e.g. 'PT1H', 'PT15M', 'P1D'"),
					stringvalidator.RegexMatches(isoDurationHasDigitPattern, "must contain at least one numeric component"),
				},
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned token ID.",
				Computed:    true,
			},
			"token": schema.StringAttribute{
				Description: "The token's secret value.",
				Computed:    true,
				Sensitive:   true,
			},
			"expires_at": schema.StringAttribute{
				Description: "Timestamp the token expires at (computed by Graylog).",
				Computed:    true,
			},
		},
	}
}

func (r *userTokenEphemeralResource) Configure(ctx context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.GraylogClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Ephemeral Resource Configure Type",
			fmt.Sprintf("Expected *client.GraylogClient, got: %T. Please report this issue to the provider developers.", req.ProviderData))
		return
	}
	r.client = c
}

func (r *userTokenEphemeralResource) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var data userTokenEphemeralResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ttl := data.TokenTTL.ValueString()
	if data.TokenTTL.IsNull() {
		ttl = defaultEphemeralTokenTTL
	}
	userID := data.UserID.ValueString()

	token, err := r.client.GenerateToken(ctx, userID, data.Name.ValueString(), ttl)
	if err != nil {
		resp.Diagnostics.AddError("Error Generating Graylog User Token", err.Error())
		return
	}

	// Terraform doesn't call Close after a failed Open: revoke the token
	// here if anything below fails, or it would stay valid until its TTL.
	defer func() {
		if !resp.Diagnostics.HasError() {
			return
		}
		if err := r.client.RevokeToken(ctx, userID, token.ID); err != nil {
			resp.Diagnostics.AddError("Error Revoking Graylog User Token",
				fmt.Sprintf("Open failed after generating token %s of user %s, and revoking it failed too: %s. It expires on its own at the end of its token_ttl.", token.ID, userID, err))
		}
	}()

	private, err := json.Marshal(ephemeralTokenPrivate{UserID: userID, TokenID: token.ID})
	if err != nil {
		resp.Diagnostics.AddError("Error Saving Graylog User Token ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, ephemeralTokenPrivateKey, private)...)

	data.ID = types.StringValue(token.ID)
	data.Token = types.StringValue(token.Secret)
	data.TokenTTL = types.StringValue(ttl)

	// The generate response has no expires_at: read it from the token list.
	data.ExpiresAt = types.StringNull()
	listed, err := r.client.GetToken(ctx, userID, token.ID)
	switch {
	case err != nil:
		resp.Diagnostics.AddWarning("Could Not Read the Token's Expiry",
			fmt.Sprintf("The token was generated, but reading its expires_at failed: %s", err))
	case listed != nil && listed.ExpiresAt != "":
		data.ExpiresAt = types.StringValue(listed.ExpiresAt)
	}

	resp.Diagnostics.Append(resp.Result.Set(ctx, &data)...)
}

func (r *userTokenEphemeralResource) Close(ctx context.Context, req ephemeral.CloseRequest, resp *ephemeral.CloseResponse) {
	raw, diags := req.Private.GetKey(ctx, ephemeralTokenPrivateKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || raw == nil {
		return
	}
	var private ephemeralTokenPrivate
	if err := json.Unmarshal(raw, &private); err != nil {
		resp.Diagnostics.AddError("Error Reading Graylog User Token ID", err.Error())
		return
	}

	// A token already gone (revoked by hand, or its user deleted) is fine.
	if err := r.client.RevokeToken(ctx, private.UserID, private.TokenID); err != nil {
		resp.Diagnostics.AddError("Error Revoking Graylog User Token",
			fmt.Sprintf("Could not revoke token %s of user %s: %s. It expires on its own at the end of its token_ttl.", private.TokenID, private.UserID, err))
		return
	}
	tflog.Debug(ctx, "Revoked ephemeral Graylog user token", map[string]interface{}{"user_id": private.UserID, "token_id": private.TokenID})
}
