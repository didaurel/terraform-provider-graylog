// content_pack_installation_resource.go - Terraform resource installing a
// Graylog content pack revision
//
// Installing creates the revision's entities. Graylog can't change an
// installation, so any change of the values installed reinstalls
// (uninstall, then install); ModifyPlan compares the parameters with the
// defaults filled in.
// Uninstalling deletes the entities the installation created, except the
// ones it found already there or another installation uses; with
// uninstall_on_destroy = false, destroying only forgets the installation.
//
// Graylog requires a value of the declared type for every parameter the
// revision declares, and answers a bare 500 otherwise: the provider fills
// in the declared defaults, converts the values, and reports missing or
// unknown parameters itself.
package provider

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                   = &contentPackInstallationResource{}
	_ resource.ResourceWithConfigure      = &contentPackInstallationResource{}
	_ resource.ResourceWithImportState    = &contentPackInstallationResource{}
	_ resource.ResourceWithModifyPlan     = &contentPackInstallationResource{}
	_ resource.ResourceWithValidateConfig = &contentPackInstallationResource{}
)

type contentPackInstallationResource struct {
	client *client.GraylogClient
}

type contentPackInstallationModel struct {
	ID                  types.String `tfsdk:"id"`
	PackID              types.String `tfsdk:"pack_id"`
	Rev                 types.Int64  `tfsdk:"rev"`
	Parameters          types.Map    `tfsdk:"parameters"`
	ParametersWO        types.Map    `tfsdk:"parameters_wo"`
	ParametersWOVersion types.String `tfsdk:"parameters_wo_version"`
	Comment             types.String `tfsdk:"comment"`
	UninstallOnDestroy  types.Bool   `tfsdk:"uninstall_on_destroy"`
	Entities            types.List   `tfsdk:"entities"`
}

var contentPackEntityAttrTypes = map[string]attr.Type{
	"id":              types.StringType,
	"type":            types.StringType,
	"title":           types.StringType,
	"found_on_system": types.BoolType,
}

func NewContentPackInstallationResource() resource.Resource {
	return &contentPackInstallationResource{}
}

func (r *contentPackInstallationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_content_pack_installation"
}

func (r *contentPackInstallationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Installs a Graylog content pack revision, which creates its entities (inputs, streams, dashboards...). " +
			"Graylog can't change an installation: changing pack_id, rev, comment, a parameter's value or parameters_wo_version uninstalls and installs again, which recreates the entities with new IDs. " +
			"Destroying it uninstalls the revision: Graylog deletes the entities this installation created, with what was added to them since, " +
			"but not the ones it found already there or another installation uses. Imported with <pack_id>/<installation_id>.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "The installation's ID.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pack_id": schema.StringAttribute{
				Description:   "ID of the content pack, e.g. graylog_content_pack's pack_id.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"rev": schema.Int64Attribute{
				Description:   "Revision to install, e.g. graylog_content_pack's rev.",
				Required:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"parameters": schema.MapAttribute{
				Description: "Values for the parameters the revision declares, by name, as strings: they are converted to each parameter's type " +
					"(string, integer, long, float, double, boolean). A parameter left out gets its declared default; one without a default must be set. " +
					"A change that gives every parameter the same value, such as leaving out or setting a parameter to its default, doesn't reinstall. " +
					"After an import, this holds every parameter's value, defaults and secrets included, and the configuration can leave the defaults out " +
					"and move the secrets to parameters_wo. Sensitive, but stored in the state: for a secret, use parameters_wo.",
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
				// No RequiresReplace: ModifyPlan reinstalls only when a value
				// actually changes.
			},
			"parameters_wo": schema.MapAttribute{
				Description: "Values for parameters holding secrets (passwords, API keys...), like parameters but WriteOnly: never stored in plan or state " +
					"(Terraform/OpenTofu >= 1.11). A parameter can't be in both. Requires parameters_wo_version; change it to install new values, which reinstalls. " +
					"Graylog itself still stores the installation's parameters in clear, readable through its API.",
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
				WriteOnly:   true,
			},
			"parameters_wo_version": schema.StringAttribute{
				Description: "Arbitrary value; change it to install new parameters_wo values, which reinstalls. A write-only value alone never produces a diff. " +
					"Setting it for the first time (after an import, or to move a secret out of parameters) compares the values with the installed ones and reinstalls only if they differ. " +
					"Removing it (moving secrets back to parameters) always reinstalls: the values installed from parameters_wo are stored nowhere to compare with.",
				Optional: true,
			},
			"comment": schema.StringAttribute{
				Description:   "Comment Graylog stores with the installation. Defaults to \"\".",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString(""),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"uninstall_on_destroy": schema.BoolAttribute{
				Description: "Whether destroying the resource uninstalls the revision, deleting the entities it created. " +
					"With false, destroying only removes the resource from the state, and the entities stay. Defaults to true.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"entities": schema.ListNestedAttribute{
				Description:   "The entities the installation created or found already there.",
				Computed:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.StringAttribute{Description: "The entity's ID in Graylog.", Computed: true},
						"type":            schema.StringAttribute{Description: "Entity type, e.g. stream, input, grok_pattern.", Computed: true},
						"title":           schema.StringAttribute{Description: "The entity's title or name.", Computed: true},
						"found_on_system": schema.BoolAttribute{Description: "Whether the entity existed before the installation: uninstalling leaves it.", Computed: true},
					},
				},
			},
		},
	}
}

func (r *contentPackInstallationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *contentPackInstallationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config contentPackInstallationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	switch {
	case !config.ParametersWO.IsNull() && !config.ParametersWO.IsUnknown() && config.ParametersWOVersion.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("parameters_wo_version"), "Missing parameters_wo_version",
			"Set parameters_wo_version with parameters_wo, and change it to install new values: a write-only value alone never produces a diff.")
	case config.ParametersWO.IsNull() && !config.ParametersWOVersion.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("parameters_wo_version"), "Unused parameters_wo_version", "parameters_wo_version only applies to parameters_wo.")
	}
	if config.Parameters.IsUnknown() || config.ParametersWO.IsUnknown() {
		return
	}
	var both []string
	for name := range config.ParametersWO.Elements() {
		if _, ok := config.Parameters.Elements()[name]; ok {
			both = append(both, name)
		}
	}
	if len(both) > 0 {
		sort.Strings(both)
		resp.Diagnostics.AddAttributeError(path.Root("parameters_wo"), "Conflicting content pack parameters",
			fmt.Sprintf("Set each parameter in only one of parameters and parameters_wo: %s.", strings.Join(both, ", ")))
	}
}

// contentPackParameters builds the values Graylog requires: one per
// parameter the pack declares, from values (converted to the declared
// type) or the declared default.
func contentPackParameters(pack map[string]any, values map[string]string) (map[string]client.ValueReference, error) {
	declared, _ := pack["parameters"].([]any)
	result := make(map[string]client.ValueReference, len(declared))
	names := make([]string, 0, len(declared))
	var missing []string
	for _, p := range declared {
		parameter, _ := p.(map[string]any)
		name, _ := parameter["name"].(string)
		valueType, _ := parameter["type"].(string)
		if name == "" {
			continue
		}
		names = append(names, name)
		raw, set := values[name]
		if !set {
			if def, ok := parameter["default_value"]; ok && def != nil {
				result[name] = client.ValueReference{Type: valueType, Value: def}
			} else {
				missing = append(missing, name)
			}
			continue
		}
		value, err := convertParameter(raw, valueType)
		if err != nil {
			return nil, fmt.Errorf("parameter %q: %w", name, err)
		}
		result[name] = client.ValueReference{Type: valueType, Value: value}
	}
	sort.Strings(names)
	var unknown []string
	for name := range values {
		if _, ok := result[name]; !ok && !slices.Contains(missing, name) {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	sort.Strings(missing)
	declaredList := "none"
	if len(names) > 0 {
		declaredList = strings.Join(names, ", ")
	}
	switch {
	case len(unknown) > 0:
		return nil, fmt.Errorf("the content pack declares no parameter %s (declared: %s)", strings.Join(unknown, ", "), declaredList)
	case len(missing) > 0:
		return nil, fmt.Errorf("parameters without a default must be set: %s", strings.Join(missing, ", "))
	}
	return result, nil
}

// convertParameter converts a parameter value given as a string to the
// declared type.
func convertParameter(raw, valueType string) (any, error) {
	switch valueType {
	case "string":
		return raw, nil
	case "integer", "long":
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not an integer (type %s)", raw, valueType)
		}
		return v, nil
	case "float", "double":
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a number (type %s)", raw, valueType)
		}
		return v, nil
	case "boolean":
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("%q is not true or false", raw)
		}
		return v, nil
	default:
		return nil, fmt.Errorf("unsupported parameter type %q", valueType)
	}
}

// parameterString is the inverse of convertParameter, for an import.
func parameterString(v client.ValueReference) string {
	switch value := v.Value.(type) {
	case string:
		return value
	case float64:
		if v.Type == "integer" || v.Type == "long" {
			return strconv.FormatInt(int64(value), 10)
		}
		return strconv.FormatFloat(value, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	default:
		return fmt.Sprint(value)
	}
}

func (r *contentPackInstallationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contentPackInstallationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	packID, rev := plan.PackID.ValueString(), plan.Rev.ValueInt64()
	pack, err := r.client.GetContentPack(ctx, packID, rev)
	if err != nil {
		resp.Diagnostics.AddError("Error reading content pack", fmt.Sprintf("Could not read content pack %s rev %d: %s", packID, rev, err))
		return
	}
	if pack == nil {
		resp.Diagnostics.AddAttributeError(path.Root("pack_id"), "Content pack not found", fmt.Sprintf("Graylog has no content pack %s rev %d.", packID, rev))
		return
	}
	// parameters_wo is only in the configuration: the framework nulls it
	// in the plan.
	var configWO types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("parameters_wo"), &configWO)...)
	values, secrets := map[string]string{}, map[string]string{}
	resp.Diagnostics.Append(plan.Parameters.ElementsAs(ctx, &values, false)...)
	resp.Diagnostics.Append(configWO.ElementsAs(ctx, &secrets, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	maps.Copy(values, secrets)
	parameters, err := contentPackParameters(pack, values)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("parameters"), "Invalid content pack parameters", fmt.Sprintf("Content pack %s rev %d: %s.", packID, rev, err))
		return
	}
	installation, err := r.client.InstallContentPack(ctx, packID, rev, parameters, plan.Comment.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error installing content pack", fmt.Sprintf("Could not install content pack %s rev %d: %s", packID, rev, err))
		return
	}
	plan.ID = types.StringValue(installation.ID)
	resp.Diagnostics.Append(setContentPackEntities(installation, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func setContentPackEntities(installation *client.ContentPackInstallation, model *contentPackInstallationModel) (diags diag.Diagnostics) {
	entities := make([]attr.Value, 0, len(installation.Entities))
	for _, e := range installation.Entities {
		value, d := types.ObjectValue(contentPackEntityAttrTypes, map[string]attr.Value{
			"id":              types.StringValue(e.ID),
			"type":            types.StringValue(e.TypeName()),
			"title":           types.StringValue(e.Title),
			"found_on_system": types.BoolValue(e.FoundOnSystem),
		})
		diags.Append(d...)
		entities = append(entities, value)
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: contentPackEntityAttrTypes}, entities)
	diags.Append(d...)
	model.Entities = list
	return diags
}

func (r *contentPackInstallationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state contentPackInstallationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	packID, id := state.PackID.ValueString(), state.ID.ValueString()
	installation, err := r.client.GetContentPackInstallation(ctx, packID, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading content pack installation", fmt.Sprintf("Could not read installation %s of content pack %s: %s", id, packID, err))
		return
	}
	if installation == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Rev = types.Int64Value(installation.ContentPackRevision)
	state.Comment = types.StringValue(installation.Comment)
	if state.UninstallOnDestroy.IsNull() {
		state.UninstallOnDestroy = types.BoolValue(true)
	}
	// Graylog stores every parameter, defaults included: keep the
	// configured ones, except right after an import (marked in private
	// state by ImportState), which has none.
	imported, d := req.Private.GetKey(ctx, importedKey)
	resp.Diagnostics.Append(d...)
	if len(imported) > 0 {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, nil)...)
	}
	if len(imported) > 0 && len(installation.Parameters) > 0 {
		values := make(map[string]attr.Value, len(installation.Parameters))
		for name, v := range installation.Parameters {
			values[name] = types.StringValue(parameterString(v))
		}
		parameters, d := types.MapValue(types.StringType, values)
		resp.Diagnostics.Append(d...)
		state.Parameters = parameters
		resp.Diagnostics.AddWarning("Content pack parameters imported into the state",
			fmt.Sprintf("Graylog returns installation %s's parameters in clear, secrets included: they are now in the state's parameters (sensitive, but stored in clear). "+
				"Configure the secret ones with parameters_wo and parameters_wo_version: the next apply removes them from the state without reinstalling, if the values are the same.", id))
	}
	resp.Diagnostics.Append(setContentPackEntities(installation, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// ModifyPlan checks the parameters against the revision at plan time, so
// that a mistake doesn't uninstall before failing, reinstalls only when a
// parameter's value actually changes (not when a default is left out or
// written out), and warns about any reinstall, and about the entities a
// destroy deletes.
//
// parameters_wo values are only in the configuration. Their keys missing
// from the state's parameters are taken as installed with the current
// values while parameters_wo_version stays the same; a new version
// reinstalls, except the first one set (after an import, or when moving a
// secret out of parameters), which compares with the state's values.
func (r *contentPackInstallationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	var state *contentPackInstallationModel
	if !req.State.Raw.IsNull() {
		state = &contentPackInstallationModel{}
		resp.Diagnostics.Append(req.State.Get(ctx, state)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if req.Plan.Raw.IsNull() {
		if state != nil && state.UninstallOnDestroy.ValueBool() {
			if warning := contentPackDestroyWarning(ctx, *state); warning != "" {
				resp.Diagnostics.AddWarning("Content pack entities deleted", warning)
			}
		}
		return
	}
	var plan contentPackInstallationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var configWO types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("parameters_wo"), &configWO)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sameRevision := state != nil && state.PackID.Equal(plan.PackID) && state.Rev.Equal(plan.Rev)
	var secretsChanged, compare, versionChanged bool
	if sameRevision {
		secretsChanged, compare = parameterChanges(*state, plan)
		versionChanged = !state.ParametersWOVersion.Equal(plan.ParametersWOVersion)
	}

	values, known := knownParameters(plan.Parameters)
	secrets, secretsKnown := knownParameters(configWO)
	known = known && secretsKnown
	if known {
		maps.Copy(values, secrets)
	}
	replace := compare
	if r.client != nil && known && !plan.PackID.IsUnknown() && !plan.Rev.IsUnknown() && (!sameRevision || compare) {
		packID, rev := plan.PackID.ValueString(), plan.Rev.ValueInt64()
		pack, err := r.client.GetContentPack(ctx, packID, rev)
		if err != nil {
			resp.Diagnostics.AddError("Error reading content pack", fmt.Sprintf("Could not read content pack %s rev %d: %s", packID, rev, err))
			return
		}
		// A revision not uploaded yet is checked at apply time.
		if pack != nil {
			if _, err := contentPackParameters(pack, values); err != nil {
				resp.Diagnostics.AddAttributeError(path.Root("parameters"), "Invalid content pack parameters", fmt.Sprintf("Content pack %s rev %d: %s.", packID, rev, err))
				return
			}
			if compare {
				old, _ := knownParameters(state.Parameters)
				replace = !sameParameterValues(pack, installedParameters(old, secrets, versionChanged), values)
			}
		}
	}
	// Terraform only replaces for a path whose value changes: with
	// parameters unchanged, that's parameters_wo_version.
	switch {
	case secretsChanged, replace && versionChanged:
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("parameters_wo_version"))
	case replace:
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("parameters"))
	}
	if state != nil && (!sameRevision || secretsChanged || replace || !state.Comment.Equal(plan.Comment)) {
		resp.Diagnostics.AddWarning("Content pack reinstalled",
			fmt.Sprintf("Installation %s of content pack %s is uninstalled, then installed again: Graylog deletes the entities it created, "+
				"with what was added to them since, and creates them again with new IDs.", state.ID.ValueString(), state.PackID.ValueString()))
	}
}

// parameterChanges compares the parameters of the state and the plan of
// the same revision: secretsChanged when a new parameters_wo_version
// replaces one already installed (or isn't known yet), which reinstalls;
// compare when the values may differ and must be compared.
func parameterChanges(state, plan contentPackInstallationModel) (secretsChanged, compare bool) {
	versionChanged := !state.ParametersWOVersion.Equal(plan.ParametersWOVersion)
	if versionChanged && (!state.ParametersWOVersion.IsNull() || plan.ParametersWOVersion.IsUnknown()) {
		return true, false
	}
	return false, versionChanged || !state.Parameters.Equal(plan.Parameters)
}

// installedParameters returns the values installed: the state's
// parameters, plus, while parameters_wo_version is unchanged, the
// parameters_wo values the state doesn't have (installed from the same
// configuration). A first parameters_wo_version compares with the state
// alone, which holds every value after an import.
func installedParameters(state, secrets map[string]string, versionChanged bool) map[string]string {
	installed := maps.Clone(state)
	if installed == nil {
		installed = map[string]string{}
	}
	if !versionChanged {
		for name, v := range secrets {
			if _, ok := installed[name]; !ok {
				installed[name] = v
			}
		}
	}
	return installed
}

// maxListedEntities bounds the entities a warning names.
const maxListedEntities = 10

// contentPackDestroyWarning names the entities uninstalling deletes: the
// ones the installation created, not the ones it found on the system.
func contentPackDestroyWarning(ctx context.Context, state contentPackInstallationModel) string {
	var entities []struct {
		ID            string `tfsdk:"id"`
		Type          string `tfsdk:"type"`
		Title         string `tfsdk:"title"`
		FoundOnSystem bool   `tfsdk:"found_on_system"`
	}
	if state.Entities.ElementsAs(ctx, &entities, false).HasError() {
		return ""
	}
	var names []string
	for _, e := range entities {
		if !e.FoundOnSystem {
			names = append(names, fmt.Sprintf("%s %q", e.Type, e.Title))
		}
	}
	if len(names) == 0 {
		return ""
	}
	listed := strings.Join(names[:min(len(names), maxListedEntities)], ", ")
	if len(names) > maxListedEntities {
		listed += fmt.Sprintf(" and %d more", len(names)-maxListedEntities)
	}
	return fmt.Sprintf("Destroying installation %s of content pack %s uninstalls it: Graylog deletes the %d entities it created, "+
		"with what was added to them since: %s. To keep them, set uninstall_on_destroy = false and apply before destroying.",
		state.ID.ValueString(), state.PackID.ValueString(), len(names), listed)
}

// knownParameters returns the values of a parameters map, and false if the
// map or one of its values isn't known yet.
func knownParameters(m types.Map) (map[string]string, bool) {
	if m.IsUnknown() {
		return nil, false
	}
	values := make(map[string]string, len(m.Elements()))
	for name, v := range m.Elements() {
		s, ok := v.(types.String)
		if !ok || s.IsUnknown() {
			return nil, false
		}
		values[name] = s.ValueString()
	}
	return values, true
}

// sameParameterValues tells whether two sets of parameter values install
// the revision the same way, defaults filled in and values converted.
func sameParameterValues(pack map[string]any, a, b map[string]string) bool {
	ra, err := contentPackParameters(pack, a)
	if err != nil {
		return false
	}
	rb, err := contentPackParameters(pack, b)
	if err != nil || len(ra) != len(rb) {
		return false
	}
	for name, v := range ra {
		w, ok := rb[name]
		if !ok || parameterString(v) != parameterString(w) {
			return false
		}
	}
	return true
}

// Update only stores the plan: Graylog can't change an installation, and
// ModifyPlan reinstalls for every change but uninstall_on_destroy and
// parameters giving the same values.
func (r *contentPackInstallationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan contentPackInstallationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *contentPackInstallationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state contentPackInstallationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !state.UninstallOnDestroy.ValueBool() {
		return
	}
	packID, id := state.PackID.ValueString(), state.ID.ValueString()
	failed, err := r.client.UninstallContentPack(ctx, packID, id)
	if err != nil {
		resp.Diagnostics.AddError("Error uninstalling content pack", fmt.Sprintf("Could not uninstall installation %s of content pack %s: %s", id, packID, err))
		return
	}
	if len(failed) > 0 {
		resp.Diagnostics.AddWarning("Some entities were not deleted",
			fmt.Sprintf("Installation %s of content pack %s is uninstalled, but Graylog failed to delete these entities, which stay without an installation: %s. Delete them in Graylog if they aren't needed.", id, packID, strings.Join(failed, ", ")))
	}
}

func (r *contentPackInstallationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	packID, id, ok := strings.Cut(req.ID, "/")
	if !ok || packID == "" || id == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <pack_id>/<installation_id>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pack_id"), packID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, []byte(`true`))...)
}

// importedKey marks, in private state, an installation just imported, so
// that Read fills parameters in once.
const importedKey = "imported"
