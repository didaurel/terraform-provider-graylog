// role_data_source.go - Data source Terraform pour les rôles Graylog
//
// Une data source permet de LIRE des données existantes (read-only).
// Contrairement à une ressource, elle ne crée/modifie/supprime rien.
//
// Utilisation dans .tf:
//
//	data "graylog_role" "admin" {
//	  name = "Admin"
//	}
//
//	# Puis utiliser: data.graylog_role.admin.permissions
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-graylog/internal/client"
)

// Vérifie que roleDataSource implémente les interfaces requises
var (
	_ datasource.DataSource              = &roleDataSource{}
	_ datasource.DataSourceWithConfigure = &roleDataSource{}
)

// roleDataSource implémente la data source graylog_role
type roleDataSource struct {
	client *client.GraylogClient
}

// roleDataSourceModel est le modèle de données pour la data source
type roleDataSourceModel struct {
	// Name est le critère de recherche (input)
	Name types.String `tfsdk:"name"`
	// Les champs suivants sont des outputs (Computed)
	Description types.String `tfsdk:"description"`
	Permissions types.Set    `tfsdk:"permissions"`
	ReadOnly    types.Bool   `tfsdk:"read_only"`
}

// NewRoleDataSource crée une nouvelle instance de la data source
func NewRoleDataSource() datasource.DataSource {
	return &roleDataSource{}
}

// Metadata définit le nom de la data source
func (d *roleDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	// TypeName sera "graylog_role" (préfixe du provider + "_role")
	resp.TypeName = req.ProviderTypeName + "_role"
}

// Schema définit le schéma de la data source
func (d *roleDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Récupère les informations d'un rôle Graylog existant",
		Attributes: map[string]schema.Attribute{
			// Input: le nom du rôle à rechercher
			"name": schema.StringAttribute{
				Description: "Nom du rôle à rechercher",
				Required:    true,
			},
			// Outputs: valeurs retournées par l'API
			"description": schema.StringAttribute{
				Description: "Description du rôle",
				Computed:    true,
			},
			"permissions": schema.SetAttribute{
				Description: "Ensemble des permissions du rôle",
				Computed:    true,
				ElementType: types.StringType,
			},
			"read_only": schema.BoolAttribute{
				Description: "Indique si le rôle est en lecture seule (built-in)",
				Computed:    true,
			},
		},
	}
}

// Configure reçoit le client API depuis le provider
func (d *roleDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.GraylogClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.GraylogClient, got: %T", req.ProviderData),
		)
		return
	}

	d.client = client
}

// Read récupère les données du rôle depuis l'API
func (d *roleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	// 1. Lire la configuration (le nom du rôle recherché)
	var config roleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Appeler l'API pour récupérer le rôle
	role, err := d.client.GetRole(config.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading role",
			fmt.Sprintf("Could not read role %s: %s", config.Name.ValueString(), err),
		)
		return
	}

	// 3. Vérifier que le rôle existe
	if role == nil {
		resp.Diagnostics.AddError(
			"Role not found",
			fmt.Sprintf("Role '%s' does not exist in Graylog", config.Name.ValueString()),
		)
		return
	}

	// 4. Mapper les données de l'API vers le modèle Terraform
	config.Description = types.StringValue(role.Description)
	config.ReadOnly = types.BoolValue(role.ReadOnly)

	// Convertir les permissions en types.Set
	permissionsSet, diags := types.SetValueFrom(ctx, types.StringType, role.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Permissions = permissionsSet

	// 5. Sauvegarder le state
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
