// provider.go - Définition du provider Graylog
//
// Ce fichier contient la logique principale du provider:
// - Configuration (URL, credentials)
// - Liste des ressources et data sources
// - Initialisation du client API
package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-graylog/internal/client"
)

// Vérifie que GraylogProvider implémente l'interface provider.Provider
var _ provider.Provider = &GraylogProvider{}

// GraylogProvider définit le provider Terraform pour Graylog
type GraylogProvider struct {
	// version est la version du provider, injectée au build
	version string
}

// GraylogProviderModel décrit les données de configuration du provider
// Ces champs correspondent au bloc "provider" dans le fichier .tf
type GraylogProviderModel struct {
	// URL de l'API Graylog (ex: https://graylog.example.com/api)
	Endpoint types.String `tfsdk:"endpoint"`
	// Type d'authentification: "basic" ou "token"
	AuthType types.String `tfsdk:"auth_type"`
	// Nom d'utilisateur pour l'authentification Basic
	Username types.String `tfsdk:"username"`
	// Mot de passe pour l'authentification Basic
	Password types.String `tfsdk:"password"`
	// Token pour l'authentification par token
	Token types.String `tfsdk:"token"`
	// Headers personnalisés à ajouter aux requêtes
	Headers types.Map `tfsdk:"headers"`
}

// New crée une nouvelle instance du provider
// Cette fonction est appelée par main.go
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &GraylogProvider{
			version: version,
		}
	}
}

// Metadata retourne les métadonnées du provider (nom)
func (p *GraylogProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	// TypeName est utilisé comme préfixe pour toutes les ressources
	// Ex: graylog_role, graylog_stream, etc.
	resp.TypeName = "graylog"
	resp.Version = p.version
}

// Schema définit le schéma de configuration du provider
// C'est ce que l'utilisateur configure dans le bloc "provider"
func (p *GraylogProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Provider Terraform pour gérer les ressources Graylog",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Description: "URL de l'API Graylog (ex: https://graylog.example.com/api)",
				Required:    true,
			},
			"auth_type": schema.StringAttribute{
				Description: "Type d'authentification: 'basic' (défaut) ou 'token'",
				Optional:    true,
			},
			"username": schema.StringAttribute{
				Description: "Nom d'utilisateur pour l'authentification Basic",
				Optional:    true,
			},
			"password": schema.StringAttribute{
				Description: "Mot de passe pour l'authentification Basic",
				Optional:    true,
				Sensitive:   true,
			},
			"token": schema.StringAttribute{
				Description: "Token pour l'authentification par token (Bearer)",
				Optional:    true,
				Sensitive:   true,
			},
			"headers": schema.MapAttribute{
				Description: "Headers personnalisés à ajouter à chaque requête API",
				Optional:    true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure initialise le provider avec la configuration fournie
// Cette méthode est appelée une fois au début de l'exécution Terraform
func (p *GraylogProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config GraylogProviderModel

	// Lit la configuration depuis le fichier .tf
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Vérifie que les valeurs ne sont pas inconnues (cas des variables non résolues)
	if config.Endpoint.IsUnknown() {
		resp.Diagnostics.AddError(
			"Unknown Graylog API Endpoint",
			"The provider cannot create the Graylog API client as there is an unknown configuration value for the API endpoint.",
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Détermine le type d'authentification
	authType := client.AuthTypeBasic
	if !config.AuthType.IsNull() && config.AuthType.ValueString() != "" {
		authType = config.AuthType.ValueString()
	} else if !config.Token.IsNull() && config.Token.ValueString() != "" {
		// Si token est fourni sans auth_type, on utilise token
		authType = client.AuthTypeToken
	}

	// Crée le client API Graylog selon le type d'authentification
	var graylogClient *client.GraylogClient

	switch authType {
	case client.AuthTypeToken:
		if config.Token.IsNull() || config.Token.ValueString() == "" {
			resp.Diagnostics.AddError(
				"Missing Token",
				"Le type d'authentification 'token' nécessite un token.",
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
				"Le type d'authentification 'basic' nécessite un username.",
			)
			return
		}
		if config.Password.IsNull() || config.Password.ValueString() == "" {
			resp.Diagnostics.AddError(
				"Missing Password",
				"Le type d'authentification 'basic' nécessite un password.",
			)
			return
		}
		graylogClient = client.NewGraylogClient(
			config.Endpoint.ValueString(),
			config.Username.ValueString(),
			config.Password.ValueString(),
		)
	}

	// Ajoute les headers personnalisés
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

	// Stocke le client pour qu'il soit disponible dans les ressources et data sources
	// resp.DataSourceData est passé aux data sources
	// resp.ResourceData est passé aux ressources
	resp.DataSourceData = graylogClient
	resp.ResourceData = graylogClient
}

// DataSources retourne la liste des data sources disponibles
func (p *GraylogProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		// Les data sources permettent de lire des données existantes
		// Ex: data "graylog_role" "admin" { name = "Admin" }
		NewRoleDataSource,
	}
}

// Resources retourne la liste des ressources disponibles
func (p *GraylogProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		// Les ressources permettent de créer/modifier/supprimer
		// Ex: resource "graylog_role" "my_role" { ... }
		NewRoleResource,
	}
}
