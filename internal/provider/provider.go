// provider.go - Graylog provider definition
//
// This file contains the provider's core logic:
// - Configuration (URL, credentials)
// - List of resources and data sources
// - API client initialization
package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Ensures GraylogProvider implements the provider.Provider interface
var _ provider.Provider = &GraylogProvider{}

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
				Description: "Graylog API URL (e.g. https://graylog.example.com/api)",
				Required:    true,
			},
			"auth_type": schema.StringAttribute{
				Description: "Authentication type: 'basic' (default) or 'token'",
				Optional:    true,
			},
			"username": schema.StringAttribute{
				Description: "Username for Basic authentication",
				Optional:    true,
			},
			"password": schema.StringAttribute{
				Description: "Password for Basic authentication",
				Optional:    true,
				Sensitive:   true,
			},
			"token": schema.StringAttribute{
				Description: "Token for token authentication (Bearer)",
				Optional:    true,
				Sensitive:   true,
			},
			"headers": schema.MapAttribute{
				Description: "Custom headers added to every API request",
				Optional:    true,
				ElementType: types.StringType,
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

	// Check that the values are not unknown (unresolved variables)
	if config.Endpoint.IsUnknown() {
		resp.Diagnostics.AddError(
			"Unknown Graylog API Endpoint",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for the API endpoint.",
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Determine the authentication type
	authType := client.AuthTypeBasic
	if !config.AuthType.IsNull() && config.AuthType.ValueString() != "" {
		authType = config.AuthType.ValueString()
	} else if !config.Token.IsNull() && config.Token.ValueString() != "" {
		// If a token is provided without auth_type, use token auth
		authType = client.AuthTypeToken
	}

	// Create the Graylog API client based on the authentication type
	var graylogClient *client.GraylogClient

	switch authType {
	case client.AuthTypeToken:
		if config.Token.IsNull() || config.Token.ValueString() == "" {
			resp.Diagnostics.AddError(
				"Missing Token",
				"The 'token' authentication type requires a token.",
			)
			return
		}
		graylogClient = client.NewGraylogClientWithToken(
			config.Endpoint.ValueString(),
			config.Token.ValueString(),
		)
	default:
		if config.Username.IsNull() || config.Username.ValueString() == "" {
			resp.Diagnostics.AddError(
				"Missing Username",
				"The 'basic' authentication type requires a username.",
			)
			return
		}
		if config.Password.IsNull() || config.Password.ValueString() == "" {
			resp.Diagnostics.AddError(
				"Missing Password",
				"The 'basic' authentication type requires a password.",
			)
			return
		}
		graylogClient = client.NewGraylogClient(
			config.Endpoint.ValueString(),
			config.Username.ValueString(),
			config.Password.ValueString(),
		)
	}

	// Add the custom headers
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

	// Store the client so it's available to resources and data sources
	// resp.DataSourceData is passed to data sources
	// resp.ResourceData is passed to resources
	resp.DataSourceData = graylogClient
	resp.ResourceData = graylogClient
}

// DataSources returns the list of available data sources
func (p *GraylogProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewRoleDataSource,
		NewUserDataSource,
		NewIndexSetDataSource,
		NewStreamDataSource,
	}
}

// Resources returns the list of available resources
func (p *GraylogProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewRoleResource,
		NewUserResource,
		NewIndexSetResource,
		NewStreamResource,
		NewStreamRuleResource,
		NewInputResource,
		NewExtractorResource,
	}
}
