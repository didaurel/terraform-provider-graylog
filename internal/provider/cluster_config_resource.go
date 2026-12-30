// cluster_config_resource.go - Terraform resource managing properties of
// one of Graylog's cluster configuration entries
//
// An entry is a JSON object stored under a Java class name. Graylog's PUT
// replaces the whole object and refuses incomplete ones, so the resource
// merges the configured top-level properties into the stored entry before
// writing, and only reads back the properties it manages: the others stay
// whatever Graylog or the web interface sets. Destroying the resource
// leaves the entry as is, unless reset_on_destroy deletes it: Graylog then
// goes back to the class's defaults.
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                   = &clusterConfigResource{}
	_ resource.ResourceWithConfigure      = &clusterConfigResource{}
	_ resource.ResourceWithImportState    = &clusterConfigResource{}
	_ resource.ResourceWithValidateConfig = &clusterConfigResource{}
)

// javaClassName matches a fully qualified Java class name.
var javaClassName = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)+$`)

type clusterConfigResource struct {
	client *client.GraylogClient
}

type clusterConfigResourceModel struct {
	ID     types.String         `tfsdk:"id"`
	Class  types.String         `tfsdk:"class"`
	Config jsontypes.Normalized `tfsdk:"config"`

	ResetOnDestroy types.Bool `tfsdk:"reset_on_destroy"`
}

func NewClusterConfigResource() resource.Resource {
	return &clusterConfigResource{}
}

func (r *clusterConfigResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_config"
}

func (r *clusterConfigResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages properties of one of Graylog's cluster configuration entries (search limits, sidecar, events, password policy...), " +
			"each stored as a JSON object under a Java class name. Only the top-level properties set in config are managed: " +
			"they are merged into the stored entry, and the others keep their values. " +
			"A property removed from config is no longer managed: Graylog keeps its last value (reset_on_destroy goes back to the defaults). " +
			"Declare one resource per class: two resources setting the same property of a class overwrite each other without any warning, " +
			"and reset_on_destroy on one resets the other's properties too. " +
			"Destroying the resource leaves the entry as is, unless reset_on_destroy is set.",
		Attributes: map[string]schema.Attribute{
			"reset_on_destroy": schema.BoolAttribute{
				Description: "Whether destroying the resource deletes the entry, so that Graylog goes back to the class's defaults. " +
					"That resets every property of the entry, including the ones config doesn't set. Defaults to false: the entry is left as is.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"id": schema.StringAttribute{
				Description:   "The class name (also the import ID).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"class": schema.StringAttribute{
				Description:   "Fully qualified name of the entry's Java class, e.g. org.graylog2.indexer.searches.SearchesClusterConfig.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{stringvalidator.RegexMatches(javaClassName,
					"must be a fully qualified Java class name, e.g. org.graylog2.indexer.searches.SearchesClusterConfig")},
			},
			"config": schema.StringAttribute{
				Description: "JSON object (use jsonencode) with the properties to manage. A nested object replaces the stored one whole. " +
					"When nothing is stored for the class yet, Graylog may require every property it has no default for.",
				Required:   true,
				CustomType: jsontypes.NormalizedType{},
			},
		},
	}
}

func (r *clusterConfigResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *clusterConfigResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config clusterConfigResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Config.IsNull() || config.Config.IsUnknown() {
		return
	}
	if _, err := decodeClusterConfig(config.Config.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("config"), "Invalid cluster config", err.Error())
	}
}

// decodeClusterConfig decodes a non-empty JSON object.
func decodeClusterConfig(s string) (map[string]any, error) {
	var config map[string]any
	if err := json.Unmarshal([]byte(s), &config); err != nil || config == nil {
		return nil, fmt.Errorf("config must be a JSON object, e.g. jsonencode({ key = \"value\" })")
	}
	if len(config) == 0 {
		return nil, fmt.Errorf("config must set at least one property")
	}
	return config, nil
}

func (r *clusterConfigResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clusterConfigResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *clusterConfigResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan clusterConfigResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// write merges the planned properties into the stored entry, stores it,
// and warns about the properties Graylog stored differently.
func (r *clusterConfigResource) write(ctx context.Context, plan *clusterConfigResourceModel, diags *diag.Diagnostics) {
	class := plan.Class.ValueString()
	managed, err := decodeClusterConfig(plan.Config.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("config"), "Invalid cluster config", err.Error())
		return
	}
	current, err := r.client.GetClusterConfig(ctx, class)
	if err != nil {
		diags.AddError("Error reading cluster config "+class, err.Error()+clusterConfigErrorHint(err, class, false))
		return
	}
	merged := make(map[string]any, len(current)+len(managed))
	for k, v := range current {
		merged[k] = v
	}
	for k, v := range managed {
		merged[k] = v
	}
	if err := r.client.UpdateClusterConfig(ctx, class, merged); err != nil {
		diags.AddError("Error updating cluster config "+class, err.Error()+clusterConfigErrorHint(err, class, current == nil))
		return
	}
	plan.ID = types.StringValue(class)

	stored, err := r.client.GetClusterConfig(ctx, class)
	if err != nil {
		diags.AddError("Error reading cluster config "+class, err.Error())
		return
	}
	if differing := differingProperties(filterMapToReference(stored, managed), managed); len(differing) > 0 {
		diags.AddAttributeWarning(path.Root("config"), "Graylog stored a different value",
			fmt.Sprintf("Graylog stored cluster config %s's %s differently from config, which will show as a change on the next plan. "+
				"Set config to the value Graylog stores (see terraform import, or GET /api/system/cluster_config/%s).",
				class, quotedList(differing), class))
	}
}

// differingProperties returns the sorted top-level keys of want whose
// value got differs from.
func differingProperties(got, want map[string]any) []string {
	var keys []string
	for k, v := range want {
		if !reflect.DeepEqual(got[k], v) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// clusterConfigErrorHint explains Graylog's least clear errors.
func clusterConfigErrorHint(err error, class string, nothingStored bool) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "API error 404"):
		return fmt.Sprintf("\n\nGraylog doesn't know the class %s: check its spelling, and that the plugin providing it is installed.", class)
	case nothingStored && strings.Contains(msg, "Couldn't parse cluster configuration"):
		return "\n\nNothing is stored for this class yet, so there are no stored properties to merge config into: " +
			"config must then include every property Graylog has no default for. Saving the settings once in the web interface also works."
	}
	return ""
}

func (r *clusterConfigResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state clusterConfigResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	class := state.ID.ValueString()
	stored, err := r.client.GetClusterConfig(ctx, class)
	if err != nil {
		resp.Diagnostics.AddError("Error reading cluster config "+class, err.Error())
		return
	}
	if stored == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	// After an import there's no config yet: take every non-null property.
	filtered := filterToReference(stored, state.Config, func() (map[string]bool, bool) { return nonNullKeys(stored), true })
	encoded, err := json.Marshal(filtered)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding cluster config "+class, err.Error())
		return
	}
	state.Class = types.StringValue(class)
	if state.ResetOnDestroy.IsNull() {
		// After an import: the default.
		state.ResetOnDestroy = types.BoolValue(false)
	}
	state.Config = jsontypes.NewNormalizedValue(string(encoded))
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Delete forgets the entry, which Graylog keeps, or with reset_on_destroy
// deletes it.
func (r *clusterConfigResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state clusterConfigResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !state.ResetOnDestroy.ValueBool() {
		return
	}
	class := state.ID.ValueString()
	if err := r.client.DeleteClusterConfig(ctx, class); err != nil {
		resp.Diagnostics.AddError("Error deleting cluster config "+class, err.Error())
	}
}

// ImportState takes the class name.
func (r *clusterConfigResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
