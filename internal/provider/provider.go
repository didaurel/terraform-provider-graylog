// provider.go - Graylog provider definition
//
// This file contains the provider's core logic:
// - Configuration (URL, credentials)
// - List of resources and data sources
// - API client initialization
package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Ensures GraylogProvider implements the provider.Provider interface
var (
	_ provider.Provider                       = &GraylogProvider{}
	_ provider.ProviderWithEphemeralResources = &GraylogProvider{}
)

// GraylogProvider defines the Terraform provider for Graylog
type GraylogProvider struct {
	// version is the provider version, injected at build time
	version string
}

// GraylogProviderModel describes the provider configuration data
// These fields map to the "provider" block in the .tf file
type GraylogProviderModel struct {
	// Endpoint is the Graylog API URL (e.g. https://graylog.example.com/api)
	Endpoint types.String `tfsdk:"endpoint"`
	// AuthType is the authentication type: "basic" or "token"
	AuthType types.String `tfsdk:"auth_type"`
	// Username for Basic authentication
	Username types.String `tfsdk:"username"`
	// Password for Basic authentication
	Password types.String `tfsdk:"password"`
	// Token for token authentication
	Token types.String `tfsdk:"token"`
	// Headers are custom headers added to every request
	Headers types.Map `tfsdk:"headers"`
	// CACertificate is extra trusted PEM CA certificate(s)
	CACertificate types.String `tfsdk:"ca_certificate"`
	// InsecureSkipVerify disables TLS certificate verification
	InsecureSkipVerify types.Bool `tfsdk:"insecure_skip_verify"`
	// Timeout is the per-request timeout in seconds
	Timeout types.Int64 `tfsdk:"timeout"`
}

// New creates a new provider instance
// This function is called by main.go
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &GraylogProvider{
			version: version,
		}
	}
}

// Metadata returns the provider metadata (name)
func (p *GraylogProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	// TypeName is used as the prefix for all resources
	// e.g. graylog_role, graylog_stream, etc.
	resp.TypeName = "graylog"
	resp.Version = p.version
}

// Schema defines the provider's configuration schema
// This is what the user configures in the "provider" block
func (p *GraylogProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Terraform provider for managing Graylog resources",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Description: "Graylog API URL (e.g. https://graylog.example.com/api). Can also be set via the GRAYLOG_ENDPOINT environment variable.",
				Optional:    true,
			},
			"auth_type": schema.StringAttribute{
				Description: "Authentication type: 'basic' (default) or 'token'. Inferred as 'token' if a token is set (via 'token' or GRAYLOG_TOKEN) and auth_type is left unset.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.OneOf(client.AuthTypeBasic, client.AuthTypeToken),
				},
			},
			"username": schema.StringAttribute{
				Description: "Username for Basic authentication. Can also be set via the GRAYLOG_USERNAME environment variable.",
				Optional:    true,
			},
			"password": schema.StringAttribute{
				Description: "Password for Basic authentication. Can also be set via the GRAYLOG_PASSWORD environment variable.",
				Optional:    true,
				Sensitive:   true,
			},
			"token": schema.StringAttribute{
				Description: "Token for token authentication. Can also be set via the GRAYLOG_TOKEN environment variable.",
				Optional:    true,
				Sensitive:   true,
			},
			"headers": schema.MapAttribute{
				Description: "Custom headers added to every API request (e.g. a bypass token for an auth proxy in front of Graylog). Marked sensitive since these commonly carry credentials. Applied after this provider's own auth/CSRF headers, so a key matching 'Authorization' or 'X-Requested-By' overrides them — this is intentional, to support proxies that require exactly those headers.",
				Optional:    true,
				Sensitive:   true,
				ElementType: types.StringType,
			},
			"ca_certificate": schema.StringAttribute{
				Description: "PEM-encoded CA certificate(s) trusted in addition to the system CA pool, for a Graylog behind an internal CA (e.g. ca_certificate = file(\"ca.pem\")). Can also be set via the GRAYLOG_CA_CERTIFICATE environment variable (PEM content, not a path).",
				Optional:    true,
			},
			"insecure_skip_verify": schema.BoolAttribute{
				Description: "Skip TLS certificate verification. Insecure: anyone on the network path can impersonate Graylog and read the credentials. Prefer ca_certificate. Defaults to false. Can also be set via the GRAYLOG_INSECURE_SKIP_VERIFY environment variable.",
				Optional:    true,
			},
			"timeout": schema.Int64Attribute{
				Description: "Timeout of each API request, in seconds (default 30). Retries get their own timeout. Can also be set via the GRAYLOG_TIMEOUT environment variable.",
				Optional:    true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
		},
	}
}

// Configure initializes the provider with the given configuration
// This method is called once at the start of a Terraform run
func (p *GraylogProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config GraylogProviderModel

	// Read the configuration from the .tf file
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Check that the values are not unknown (unresolved variables, e.g.
	// derived from a resource that hasn't been created yet). Every
	// connection attribute needs this, not just endpoint: an unknown
	// value's ValueString() is "" like a genuinely-unset one, so without
	// this check stringOrEnv below would silently fall through to the
	// environment variable, or to a misleading "Missing Token"/"Missing
	// Password" error that doesn't mention the real cause.
	if config.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("endpoint"),
			"Unknown Graylog API Endpoint",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for the API endpoint.",
		)
	}
	if config.AuthType.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("auth_type"),
			"Unknown Graylog Auth Type",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for auth_type.",
		)
	}
	if config.Username.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("username"),
			"Unknown Graylog Username",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for username.",
		)
	}
	if config.Password.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("password"),
			"Unknown Graylog Password",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for password.",
		)
	}
	if config.Token.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("token"),
			"Unknown Graylog Token",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for token.",
		)
	}
	if config.Headers.IsUnknown() || mapHasUnknownElement(config.Headers) {
		resp.Diagnostics.AddAttributeError(
			path.Root("headers"),
			"Unknown Graylog API Header Value",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for headers. Set it statically, or apply the source resource first (e.g. with -target).",
		)
	}

	if config.CACertificate.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("ca_certificate"),
			"Unknown Graylog CA Certificate",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for ca_certificate.",
		)
	}
	if config.InsecureSkipVerify.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("insecure_skip_verify"),
			"Unknown Graylog insecure_skip_verify",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for insecure_skip_verify.",
		)
	}
	if config.Timeout.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("timeout"),
			"Unknown Graylog Timeout",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for timeout.",
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Every connection/credential attribute can also come from an
	// environment variable, the standard Terraform provider convention —
	// this also means acceptance tests don't need secrets inlined in HCL.
	endpoint := stringOrEnv(config.Endpoint, "GRAYLOG_ENDPOINT")
	if endpoint == "" {
		resp.Diagnostics.AddError(
			"Missing Endpoint",
			"The provider requires an API endpoint, set either via the 'endpoint' attribute or the GRAYLOG_ENDPOINT environment variable.",
		)
		return
	}
	// A non-HTTPS endpoint sends every request (Basic Auth credentials or
	// an API token, plus any custom header) in clear text. This is only a
	// warning, not an error, since http:// is a legitimate choice for a
	// local/throwaway instance (e.g. acceptance-testing against a
	// container on localhost).
	if !strings.HasPrefix(endpoint, "https://") {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("endpoint"),
			"Insecure Graylog API Endpoint",
			fmt.Sprintf("The configured endpoint %q does not use https://. Credentials and any custom header will be sent in clear text. Use https:// unless this is a local/throwaway instance.", endpoint),
		)
	}
	token := stringOrEnv(config.Token, "GRAYLOG_TOKEN")
	username := stringOrEnv(config.Username, "GRAYLOG_USERNAME")
	password := stringOrEnv(config.Password, "GRAYLOG_PASSWORD")

	// Determine the authentication type
	authType := client.AuthTypeBasic
	if !config.AuthType.IsNull() && config.AuthType.ValueString() != "" {
		authType = config.AuthType.ValueString()
	} else if token != "" {
		// If a token is available (config or env) without auth_type, use token auth
		authType = client.AuthTypeToken
	}

	// Create the Graylog API client based on the authentication type
	var graylogClient *client.GraylogClient

	switch authType {
	case client.AuthTypeToken:
		if token == "" {
			resp.Diagnostics.AddError(
				"Missing Token",
				"The 'token' authentication type requires a token, set either via the 'token' attribute or the GRAYLOG_TOKEN environment variable.",
			)
			return
		}
		graylogClient = client.NewGraylogClientWithToken(endpoint, token)
	default:
		if username == "" {
			resp.Diagnostics.AddError(
				"Missing Username",
				"The 'basic' authentication type requires a username, set either via the 'username' attribute or the GRAYLOG_USERNAME environment variable.",
			)
			return
		}
		if password == "" {
			resp.Diagnostics.AddError(
				"Missing Password",
				"The 'basic' authentication type requires a password, set either via the 'password' attribute or the GRAYLOG_PASSWORD environment variable.",
			)
			return
		}
		graylogClient = client.NewGraylogClient(endpoint, username, password)
	}

	graylogClient.UserAgent = userAgent(req.TerraformVersion, p.version)

	// Add the custom headers (a custom User-Agent overrides the one above)
	if !config.Headers.IsNull() {
		headers := make(map[string]string)
		resp.Diagnostics.Append(config.Headers.ElementsAs(ctx, &headers, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for key, value := range headers {
			graylogClient.AddHeader(key, value)
		}
	}

	transportOpts, diags := transportOptions(config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if transportOpts.InsecureSkipVerify {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("insecure_skip_verify"),
			"TLS Certificate Verification Disabled",
			"insecure_skip_verify is true: the Graylog server certificate is not verified, so credentials can be intercepted. Use ca_certificate to trust an internal CA instead.",
		)
	}
	if err := graylogClient.ConfigureTransport(transportOpts); err != nil {
		resp.Diagnostics.AddError("Invalid Graylog TLS/Timeout Configuration", err.Error())
		return
	}

	// Fail fast on an endpoint that isn't a Graylog API: otherwise every
	// Read would see a 404 and silently drop its resource from state (see
	// CheckEndpoint's doc comment).
	if _, err := graylogClient.CheckEndpoint(ctx); err != nil {
		if errors.Is(err, client.ErrInvalidCredentials) {
			resp.Diagnostics.AddAttributeError(
				path.Root(credentialsAttribute(authType)),
				"Invalid Graylog Credentials",
				err.Error(),
			)
			return
		}
		resp.Diagnostics.AddAttributeError(
			path.Root("endpoint"),
			"Invalid Graylog API Endpoint",
			err.Error(),
		)
		return
	}

	// Store the client so it's available to resources and data sources
	// resp.DataSourceData is passed to data sources
	// resp.ResourceData is passed to resources
	resp.DataSourceData = graylogClient
	resp.ResourceData = graylogClient
	resp.EphemeralResourceData = graylogClient
}

// EphemeralResources returns the list of available ephemeral resources
func (p *GraylogProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{
		NewUserTokenEphemeralResource,
	}
}

// DataSources returns the list of available data sources
func (p *GraylogProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewRoleDataSource,
		NewUserDataSource,
		NewIndexSetDataSource,
		NewStreamDataSource,
		NewInputDataSource,
		NewOutputDataSource,
		NewPipelineDataSource,
		NewLookupTableDataSource,
		NewLookupCacheDataSource,
		NewLookupDataAdapterDataSource,
		NewGrokPatternDataSource,
		NewSidecarCollectorDataSource,
		NewSidecarConfigurationDataSource,
		NewSidecarDataSource,
		NewDashboardDataSource,
		NewSavedSearchDataSource,
		NewIndexSetTemplateDataSource,
		NewPipelineRuleDataSource,
		NewStreamRuleDataSource,
		NewPipelineConnectionDataSource,
		NewEntityShareDataSource,
		NewUserTokenDataSource,
		NewExtractorDataSource,
		NewEventNotificationDataSource,
		NewEventDefinitionDataSource,
		NewLDAPAuthenticationBackendDataSource,
	}
}

// Resources returns the list of available resources
func (p *GraylogProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewRoleResource,
		NewUserResource,
		NewIndexSetResource,
		NewIndexSetTemplateResource,
		NewIndexSetDefaultTemplateResource,
		NewStreamResource,
		NewStreamRuleResource,
		NewInputResource,
		NewExtractorResource,
		NewUserTokenResource,
		NewEventNotificationResource,
		NewEventDefinitionResource,
		NewGrokPatternResource,
		NewClusterConfigResource,
		NewContentPackResource,
		NewContentPackInstallationResource,
		NewDashboardResource,
		NewMessageProcessorsResource,
		NewSavedSearchResource,
		NewSidecarCollectorResource,
		NewSidecarConfigurationResource,
		NewSidecarConfigurationAssignmentResource,
		NewSidecarConfigurationVariableResource,
		NewPipelineRuleResource,
		NewPipelineResource,
		NewPipelineConnectionResource,
		NewLookupDataAdapterResource,
		NewLookupCacheResource,
		NewLookupTableResource,
		NewOutputResource,
		NewStreamOutputResource,
		NewLDAPAuthenticationBackendResource,
		NewEntityShareResource,
	}
}

// transportOptions resolves ca_certificate, insecure_skip_verify and
// timeout from the config, falling back to their environment variables.
func transportOptions(config GraylogProviderModel) (client.TransportOptions, diag.Diagnostics) {
	var diags diag.Diagnostics
	opts := client.TransportOptions{
		CACertificatePEM: stringOrEnv(config.CACertificate, "GRAYLOG_CA_CERTIFICATE"),
	}

	if !config.InsecureSkipVerify.IsNull() {
		opts.InsecureSkipVerify = config.InsecureSkipVerify.ValueBool()
	} else if v := os.Getenv("GRAYLOG_INSECURE_SKIP_VERIFY"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			diags.AddError("Invalid GRAYLOG_INSECURE_SKIP_VERIFY", fmt.Sprintf("Expected a boolean (true/false), got %q.", v))
		}
		opts.InsecureSkipVerify = b
	}

	var seconds int64
	if !config.Timeout.IsNull() {
		seconds = config.Timeout.ValueInt64()
	} else if v := os.Getenv("GRAYLOG_TIMEOUT"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			diags.AddError("Invalid GRAYLOG_TIMEOUT", fmt.Sprintf("Expected a whole number of seconds >= 1, got %q.", v))
		}
		seconds = n
	}
	opts.Timeout = time.Duration(seconds) * time.Second

	return opts, diags
}

// userAgent builds "Terraform/<tf> terraform-provider-graylog/<version>",
// leaving out whichever part is unknown.
func userAgent(terraformVersion, providerVersion string) string {
	ua := "terraform-provider-graylog"
	if providerVersion != "" {
		ua += "/" + providerVersion
	}
	if terraformVersion != "" {
		ua = "Terraform/" + terraformVersion + " " + ua
	}
	return ua
}

// credentialsAttribute is the attribute a credentials error points at.
func credentialsAttribute(authType string) string {
	if authType == client.AuthTypeToken {
		return "token"
	}
	return "password"
}
