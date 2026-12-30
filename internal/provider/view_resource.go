// view_resource.go - Terraform resources managing Graylog views:
// dashboards (graylog_dashboard) and saved searches (graylog_saved_search)
//
// Both are views, differing only by type. A view is (title, state: widgets, positions, titles and
// widget_mapping per query) referencing a search (queries and the search
// types the widgets compute), both taken as the JSON Graylog uses, so
// anything the web interface can build can be managed. Searches can't be
// updated: when search changes, a new one is created and the view switched
// to it, as the web interface does; Graylog cleans up the old one.
//
// Graylog pads both objects with defaults (widget filters, stream
// categories, search type limits...), so only the properties set in the
// configuration are read back (filterToReference).
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                   = &viewResource{}
	_ resource.ResourceWithConfigure      = &viewResource{}
	_ resource.ResourceWithImportState    = &viewResource{}
	_ resource.ResourceWithValidateConfig = &viewResource{}
)

// viewKind is what differs between dashboards and saved searches.
type viewKind struct {
	typeName string // resource type name, without the provider prefix
	viewType string // Graylog's view type
	noun     string // in messages: "dashboard", "saved search"
	grnType  string // for graylog_entity_share
}

var (
	dashboardKind   = viewKind{typeName: "dashboard", viewType: client.ViewTypeDashboard, noun: "dashboard", grnType: "dashboard"}
	savedSearchKind = viewKind{typeName: "saved_search", viewType: client.ViewTypeSearch, noun: "saved search", grnType: "search"}
)

func (k viewKind) other() viewKind {
	if k.viewType == client.ViewTypeDashboard {
		return savedSearchKind
	}
	return dashboardKind
}

type viewResource struct {
	client *client.GraylogClient
	kind   viewKind
}

type viewResourceModel struct {
	ID          types.String         `tfsdk:"id"`
	Title       types.String         `tfsdk:"title"`
	Summary     types.String         `tfsdk:"summary"`
	Description types.String         `tfsdk:"description"`
	Search      jsontypes.Normalized `tfsdk:"search"`
	State       jsontypes.Normalized `tfsdk:"state"`
	SearchID    types.String         `tfsdk:"search_id"`
}

func NewDashboardResource() resource.Resource {
	return &viewResource{kind: dashboardKind}
}

func NewSavedSearchResource() resource.Resource {
	return &viewResource{kind: savedSearchKind}
}

func (r *viewResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.typeName
}

func (r *viewResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: fmt.Sprintf("Manages a Graylog %[1]s. search and state take the JSON Graylog uses for the %[1]s's search and view: "+
			"build the %[1]s in the web interface, import it, and copy them from the state. "+
			"Only the properties they set are compared with Graylog's, which adds defaults. "+
			"Graylog's searches can't be updated, so any change to search, even leaving out defaults the imported state has, creates a new search: "+
			"after an import, copy search as is to keep the same search. Share it with graylog_entity_share (GRN grn::::%[2]s:<id>).",
			r.kind.noun, r.kind.grnType),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   fmt.Sprintf("The %s's ID.", r.kind.noun),
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Description: "Title.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"summary": schema.StringAttribute{
				Description: "Short summary. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"description": schema.StringAttribute{
				Description: "Description. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"search": schema.StringAttribute{
				Description: "The search, as a JSON object (use jsonencode): queries, each with its id, query, timerange and search_types " +
					"(what each widget computes, each with its id). Changing it creates a new search.",
				Required:   true,
				CustomType: jsontypes.NormalizedType{},
			},
			"state": schema.StringAttribute{
				Description: "The view state, as a JSON object (use jsonencode) keyed by query id: widgets, positions (one per widget), titles, " +
					"and widget_mapping (widget id to the ids of the search types it displays).",
				Required:   true,
				CustomType: jsontypes.NormalizedType{},
			},
			"search_id": schema.StringAttribute{
				Description:   fmt.Sprintf("ID of the search the %s references; changes with search.", r.kind.noun),
				Computed:      true,
				PlanModifiers: []planmodifier.String{searchIDModifier{}},
			},
		},
	}
}

func (r *viewResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// searchIDModifier keeps search_id when search doesn't change, and leaves
// it unknown (a new search) when it does.
type searchIDModifier struct{}

func (m searchIDModifier) Description(ctx context.Context) string {
	return "Keeps the search ID unless search changes."
}

func (m searchIDModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m searchIDModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planned, prior jsontypes.Normalized
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("search"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("search"), &prior)...)
	if resp.Diagnostics.HasError() || planned.IsUnknown() {
		return
	}
	if sameJSON(planned.ValueString(), prior.ValueString()) {
		resp.PlanValue = req.StateValue
		return
	}
	if onlyLeavesOut(planned.ValueString(), prior.ValueString()) {
		resp.Diagnostics.AddAttributeWarning(path.Root("search"), "A new search is created",
			"search only leaves out properties the state has, typically Graylog's defaults after an import, but any change to search creates a new search: "+
				"Graylog's searches can't be updated. That's harmless if the properties left out are Graylog's defaults, which it fills in again. "+
				"A property removed on purpose is removed from the new search. To avoid the new search, copy search from the state as is.")
	}
}

// onlyLeavesOut reports whether planned is prior with properties left out,
// at any depth: prior filtered down to planned's properties is planned.
func onlyLeavesOut(planned, prior string) bool {
	var p, q any
	if json.Unmarshal([]byte(planned), &p) != nil || json.Unmarshal([]byte(prior), &q) != nil {
		return false
	}
	return reflect.DeepEqual(filterValueToReference(q, p), p)
}

// sameJSON reports whether a and b decode to the same value.
func sameJSON(a, b string) bool {
	var va, vb any
	if json.Unmarshal([]byte(a), &va) != nil || json.Unmarshal([]byte(b), &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

func (r *viewResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config viewResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var search, state map[string]any
	if !config.Search.IsNull() && !config.Search.IsUnknown() {
		if json.Unmarshal([]byte(config.Search.ValueString()), &search) != nil || search == nil {
			resp.Diagnostics.AddAttributeError(path.Root("search"), "Invalid search", "search must be a JSON object (use jsonencode).")
		}
	}
	if !config.State.IsNull() && !config.State.IsUnknown() {
		if json.Unmarshal([]byte(config.State.ValueString()), &state) != nil || state == nil {
			resp.Diagnostics.AddAttributeError(path.Root("state"), "Invalid state", "state must be a JSON object (use jsonencode).")
		}
	}
	if search == nil || state == nil {
		return
	}
	for _, problem := range checkViewState(search, state) {
		resp.Diagnostics.AddAttributeError(path.Root("state"), "State doesn't match search", problem)
	}
}

// checkViewState does Graylog's consistency checks between a view's
// search and state (ViewsResource.validateSearchProperties), so they fail
// at plan time with the attribute named.
func checkViewState(search, state map[string]any) []string {
	queryIDs := map[string]bool{}
	searchTypeIDs := map[string]bool{}
	queries, _ := search["queries"].([]any)
	for _, q := range queries {
		query, _ := q.(map[string]any)
		if id, ok := query["id"].(string); ok {
			queryIDs[id] = true
		}
		searchTypes, _ := query["search_types"].([]any)
		for _, st := range searchTypes {
			if searchType, ok := st.(map[string]any); ok {
				if id, ok := searchType["id"].(string); ok {
					searchTypeIDs[id] = true
				}
			}
		}
	}

	var problems []string
	for _, queryID := range sortedKeys(state) {
		if !queryIDs[queryID] {
			problems = append(problems, fmt.Sprintf("state has an entry for query %q, which isn't the id of a query in search.", queryID))
		}
		queryState, ok := state[queryID].(map[string]any)
		if !ok {
			problems = append(problems, fmt.Sprintf("state's entry for query %q must be an object.", queryID))
			continue
		}
		mapping, _ := queryState["widget_mapping"].(map[string]any)
		for _, widgetID := range sortedKeys(mapping) {
			ids, _ := mapping[widgetID].([]any)
			for _, id := range ids {
				if s, _ := id.(string); !searchTypeIDs[s] {
					problems = append(problems, fmt.Sprintf("widget_mapping maps widget %q to search type %v, which no query in search has.", widgetID, id))
				}
			}
		}
		positions, _ := queryState["positions"].(map[string]any)
		widgets, _ := queryState["widgets"].([]any)
		for _, w := range widgets {
			widget, _ := w.(map[string]any)
			id, _ := widget["id"].(string)
			if _, ok := positions[id]; !ok {
				problems = append(problems, fmt.Sprintf("widget %q has no entry in positions.", id))
			}
		}
	}
	return problems
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// decodeView decodes plan's search and state.
func decodeView(plan *viewResourceModel, diags *diag.Diagnostics) (search, state map[string]any) {
	if err := json.Unmarshal([]byte(plan.Search.ValueString()), &search); err != nil {
		diags.AddAttributeError(path.Root("search"), "Invalid search", err.Error())
	}
	if err := json.Unmarshal([]byte(plan.State.ValueString()), &state); err != nil {
		diags.AddAttributeError(path.Root("state"), "Invalid state", err.Error())
	}
	return search, state
}

func (r *viewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan viewResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	search, state := decodeView(&plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	searchID, err := r.client.CreateSearch(ctx, search)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the "+r.kind.noun+"'s search", err.Error())
		return
	}
	view := map[string]any{"type": r.kind.viewType}
	setView(view, &plan, searchID, state)
	created, err := r.client.CreateView(ctx, view)
	if err != nil {
		resp.Diagnostics.AddError("Error creating "+r.kind.noun, err.Error())
		return
	}
	id, _ := created["id"].(string)
	if id == "" {
		resp.Diagnostics.AddError("Error creating "+r.kind.noun, "Graylog returned no ID for the created "+r.kind.noun+".")
		return
	}
	plan.ID = types.StringValue(id)
	plan.SearchID = types.StringValue(searchID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func setView(view map[string]any, plan *viewResourceModel, searchID string, state map[string]any) {
	view["title"] = plan.Title.ValueString()
	view["summary"] = plan.Summary.ValueString()
	view["description"] = plan.Description.ValueString()
	view["search_id"] = searchID
	view["state"] = state
}

func (r *viewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state viewResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	view, err := r.client.GetView(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.noun, fmt.Sprintf("Could not read %s %s: %s", r.kind.noun, id, err))
		return
	}
	if view == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if view["type"] != r.kind.viewType {
		other := r.kind.other()
		resp.Diagnostics.AddError("Not a "+r.kind.noun, fmt.Sprintf("View %s is of type %v, not %s: it's a %s (graylog_%s), not a %s.",
			id, view["type"], r.kind.viewType, other.noun, other.typeName, r.kind.noun))
		return
	}
	searchID, _ := view["search_id"].(string)
	search, err := r.client.GetSearch(ctx, searchID)
	if err != nil || search == nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.noun, fmt.Sprintf("Could not read search %s of %s %s: %v", searchID, r.kind.noun, id, err))
		return
	}
	delete(search, "id")
	viewState, _ := view["state"].(map[string]any)

	encodedSearch, err1 := json.Marshal(filterToReference(search, state.Search, func() (map[string]bool, bool) { return nonNullKeys(search), true }))
	encodedState, err2 := json.Marshal(filterToReference(viewState, state.State, func() (map[string]bool, bool) { return nonNullKeys(viewState), true }))
	if err1 != nil || err2 != nil {
		resp.Diagnostics.AddError("Error encoding "+r.kind.noun, fmt.Sprint(err1, err2))
		return
	}
	state.Title = types.StringValue(stringField(view, "title"))
	state.Summary = types.StringValue(stringField(view, "summary"))
	state.Description = types.StringValue(stringField(view, "description"))
	state.SearchID = types.StringValue(searchID)
	state.Search = jsontypes.NewNormalizedValue(string(encodedSearch))
	state.State = jsontypes.NewNormalizedValue(string(encodedState))
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func stringField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func (r *viewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior viewResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	search, state := decodeView(&plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := prior.ID.ValueString()
	// The view is updated from what Graylog has, to keep its owner,
	// creation date and the properties this resource doesn't manage.
	view, err := r.client.GetView(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.noun, fmt.Sprintf("Could not read %s %s: %s", r.kind.noun, id, err))
		return
	}
	if view == nil {
		resp.Diagnostics.AddError(strings.ToUpper(r.kind.noun[:1])+r.kind.noun[1:]+" not found", fmt.Sprintf("%s %s was deleted outside Terraform; run terraform apply again to recreate it.", r.kind.noun, id))
		return
	}
	searchID := prior.SearchID.ValueString()
	if !sameJSON(plan.Search.ValueString(), prior.Search.ValueString()) {
		if searchID, err = r.client.CreateSearch(ctx, search); err != nil {
			resp.Diagnostics.AddError("Error creating the "+r.kind.noun+"'s search", err.Error())
			return
		}
	}
	setView(view, &plan, searchID, state)
	if _, err := r.client.UpdateView(ctx, id, view); err != nil {
		resp.Diagnostics.AddError("Error updating "+r.kind.noun, fmt.Sprintf("Could not update %s %s: %s", r.kind.noun, id, err))
		return
	}
	plan.ID = prior.ID
	plan.SearchID = types.StringValue(searchID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *viewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state viewResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteView(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting "+r.kind.noun, fmt.Sprintf("Could not delete %s %s: %s", r.kind.noun, state.ID.ValueString(), err))
	}
}

func (r *viewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
