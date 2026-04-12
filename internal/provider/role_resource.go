// role_resource.go - Ressource Terraform pour les rôles Graylog
//
// Une ressource Terraform implémente le cycle de vie CRUD:
// - Create: Appelé quand la ressource est ajoutée au state
// - Read: Appelé pour synchroniser le state avec la réalité
// - Update: Appelé quand les attributs changent
// - Delete: Appelé quand la ressource est retirée
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-graylog/internal/client"
)

// Vérifie que roleResource implémente les interfaces requises
var (
	_ resource.Resource                = &roleResource{}
	_ resource.ResourceWithConfigure   = &roleResource{}
	_ resource.ResourceWithImportState = &roleResource{}
)

// roleResource implémente la ressource graylog_role
type roleResource struct {
	// client est le client API Graylog, configuré dans le provider
	client *client.GraylogClient
}

// roleResourceModel est le modèle de données Terraform pour un rôle
// Les tags `tfsdk` mappent les attributs du fichier .tf aux champs Go
type roleResourceModel struct {
	// Name est l'identifiant unique du rôle (clé primaire)
	Name types.String `tfsdk:"name"`
	// Description du rôle
	Description types.String `tfsdk:"description"`
	// Permissions est l'ensemble des permissions accordées
	Permissions types.Set `tfsdk:"permissions"`
	// ReadOnly indique si le rôle est en lecture seule (built-in)
	ReadOnly types.Bool `tfsdk:"read_only"`
}

// NewRoleResource crée une nouvelle instance de la ressource
func NewRoleResource() resource.Resource {
	return &roleResource{}
}

// Metadata définit le nom de la ressource
func (r *roleResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	// TypeName sera "graylog_role" (préfixe du provider + "_role")
	resp.TypeName = req.ProviderTypeName + "_role"
}

// Schema définit le schéma de la ressource (attributs disponibles)
func (r *roleResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Gère un rôle Graylog",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Nom unique du rôle",
				Required:    true,
				// PlanModifiers définit le comportement lors des changements
				PlanModifiers: []planmodifier.String{
					// RequiresReplace force la recréation si le nom change
					// car Graylog ne permet pas de renommer un rôle
					stringplanmodifier.RequiresReplace(),
				},
			},
			"description": schema.StringAttribute{
				Description: "Description du rôle",
				Optional:    true,
			},
			"permissions": schema.SetAttribute{
				Description: "Ensemble des permissions (ex: 'streams:read', 'dashboards:*')",
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					permissionsValidator{},
				},
			},
			"read_only": schema.BoolAttribute{
				Description: "Indique si le rôle est en lecture seule (calculé par Graylog)",
				Computed:    true, // Computed = valeur définie par le provider, pas l'utilisateur
			},
		},
	}
}

// Configure reçoit le client API depuis le provider
func (r *roleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Le client est passé via req.ProviderData (défini dans provider.Configure)
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.GraylogClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.GraylogClient, got: %T", req.ProviderData),
		)
		return
	}

	r.client = client
}

// Create crée un nouveau rôle dans Graylog
func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	// 1. Lire la configuration depuis le plan Terraform
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Convertir le modèle Terraform en structure API
	permissions, diags := r.extractPermissions(ctx, plan.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	role := &client.Role{
		Name:        plan.Name.ValueString(),
		Description: descriptionValue(plan.Description),
		Permissions: permissions,
	}

	// 3. Appeler l'API Graylog pour créer le rôle
	createdRole, err := r.client.CreateRole(role)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating role",
			fmt.Sprintf("Could not create role %s: %s", plan.Name.ValueString(), err),
		)
		return
	}

	// 4. Mettre à jour le state avec les valeurs retournées par l'API
	plan.ReadOnly = types.BoolValue(createdRole.ReadOnly)

	// 5. Sauvegarder le state
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read synchronise le state Terraform avec l'état réel dans Graylog
func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	// 1. Lire le state actuel
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Récupérer le rôle depuis l'API
	role, err := r.client.GetRole(state.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading role",
			fmt.Sprintf("Could not read role %s: %s", state.Name.ValueString(), err),
		)
		return
	}

	// 3. Si le rôle n'existe plus, le retirer du state
	if role == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	// 4. Mettre à jour le state avec les valeurs de l'API
	state.Name = types.StringValue(role.Name)
	state.Description = types.StringValue(role.Description)
	state.ReadOnly = types.BoolValue(role.ReadOnly)

	// Convertir les permissions en types.Set
	permissionsSet, diags := types.SetValueFrom(ctx, types.StringType, role.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Permissions = permissionsSet

	// 5. Sauvegarder le state
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update met à jour un rôle existant
func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// 1. Lire le plan (nouvelles valeurs) et le state (valeurs actuelles)
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Préparer la mise à jour
	permissions, diags := r.extractPermissions(ctx, plan.Permissions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	role := &client.Role{
		Name:        plan.Name.ValueString(),
		Description: descriptionValue(plan.Description),
		Permissions: permissions,
	}

	// 3. Appeler l'API pour mettre à jour
	updatedRole, err := r.client.UpdateRole(plan.Name.ValueString(), role)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating role",
			fmt.Sprintf("Could not update role %s: %s", plan.Name.ValueString(), err),
		)
		return
	}

	// 4. Mettre à jour le state
	plan.ReadOnly = types.BoolValue(updatedRole.ReadOnly)

	// 5. Sauvegarder
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete supprime un rôle
func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// 1. Lire le state pour obtenir le nom du rôle
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// 2. Appeler l'API pour supprimer
	err := r.client.DeleteRole(state.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting role",
			fmt.Sprintf("Could not delete role %s: %s", state.Name.ValueString(), err),
		)
		return
	}

	// Le state est automatiquement vidé après Delete
}

// ImportState permet d'importer un rôle existant via `terraform import`
func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

// descriptionValue retourne la valeur de la description ou une chaîne vide si nulle
func descriptionValue(d types.String) string {
	if d.IsNull() || d.IsUnknown() {
		return ""
	}
	return d.ValueString()
}

// permissionsValidator valide que les permissions ne sont pas vides
type permissionsValidator struct{}

func (v permissionsValidator) Description(ctx context.Context) string {
	return "Valide que les permissions ne contiennent pas de chaînes vides"
}

func (v permissionsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v permissionsValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var perms []types.String
	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(ctx, &perms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	for _, p := range perms {
		if p.ValueString() == "" {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Permission vide",
				"Les permissions ne peuvent pas contenir de chaînes vides",
			)
			return
		}
	}
}

// extractPermissions convertit types.Set en []string
func (r *roleResource) extractPermissions(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if set.IsNull() || set.IsUnknown() {
		return []string{}, diags
	}

	elements := make([]types.String, 0, len(set.Elements()))
	diags.Append(set.ElementsAs(ctx, &elements, false)...)

	permissions := make([]string, len(elements))
	for i, elem := range elements {
		permissions[i] = elem.ValueString()
	}

	return permissions, diags
}
