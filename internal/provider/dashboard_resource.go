// dashboard_resource.go - Terraform resource managing a Graylog dashboard
//
// A dashboard is a view (title, state: widgets, positions, titles and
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
	_ resource.Resource                   = &dashboardResource{}
	_ resource.ResourceWithConfigure      = &dashboardResource{}
	_ resource.ResourceWithImportState    = &dashboardResource{}
	_ resource.ResourceWithValidateConfig = &dashboardResource{}
)

type dashboardResource struct {
	client *client.GraylogClient
}

type dashboardResourceModel struct {
	ID          types.String         `tfsdk:"id"`
	Title       types.String         `tfsdk:"title"`
	Summary     types.String         `tfsdk:"summary"`
	Description types.String         `tfsdk:"description"`
	Search      jsontypes.Normalized `tfsdk:"search"`
	State       jsontypes.Normalized `tfsdk:"state"`
	SearchID    types.String         `tfsdk:"search_id"`
}

func NewDashboardResource() resource.Resource {
	return &dashboardResource{}
}

func (r *dashboardResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dashboard"
}

func (r *dashboardResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog dashboard. search and state take the JSON Graylog uses for the dashboard's search and view: " +
			"build the dashboard in the web interface, import it, and copy them from the state. " +
			"Only the properties they set are compared with Graylog's, which adds defaults. Share it with graylog_entity_share (GRN grn::::dashboard:<id>).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "The dashboard's ID.",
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
				Description:   "ID of the search the dashboard references; changes with search.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{searchIDModifier{}},
			},
		},
	}
}

func (r *dashboardResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	}
}

// sameJSON reports whether a and b decode to the same value.
func sameJSON(a, b string) bool {
	var va, vb any
	if json.Unmarshal([]byte(a), &va) != nil || json.Unmarshal([]byte(b), &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

func (r *dashboardResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config dashboardResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var search, state map[string]any
	if !config.Search.IsNull() && !config.Search.IsUnknown() {
		if json.Unmarshal([]byte(config.Search.ValueString()), &search) != nil || search == nil {
			resp.Diagnostics.AddAttributeError(path.Root("search"), "Invalid dashboard search", "search must be a JSON object (use jsonencode).")
		}
	}
	if !config.State.IsNull() && !config.State.IsUnknown() {
		if json.Unmarshal([]byte(config.State.ValueString()), &state) != nil || state == nil {
			resp.Diagnostics.AddAttributeError(path.Root("state"), "Invalid dashboard state", "state must be a JSON object (use jsonencode).")
		}
	}
	if search == nil || state == nil {
		return
	}
	for _, problem := range checkDashboard(search, state) {
		resp.Diagnostics.AddAttributeError(path.Root("state"), "Dashboard state doesn't match its search", problem)
	}
}

// checkDashboard does Graylog's consistency checks between a dashboard's
// search and state (ViewsResource.validateSearchProperties), so they fail
// at plan time with the attribute named.
func checkDashboard(search, state map[string]any) []string {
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

// decodeDashboard decodes plan's search and state.
func decodeDashboard(plan *dashboardResourceModel, diags *diag.Diagnostics) (search, state map[string]any) {
	if err := json.Unmarshal([]byte(plan.Search.ValueString()), &search); err != nil {
		diags.AddAttributeError(path.Root("search"), "Invalid dashboard search", err.Error())
	}
	if err := json.Unmarshal([]byte(plan.State.ValueString()), &state); err != nil {
		diags.AddAttributeError(path.Root("state"), "Invalid dashboard state", err.Error())
	}
	return search, state
}

func (r *dashboardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dashboardResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	search, state := decodeDashboard(&plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	searchID, err := r.client.CreateSearch(ctx, search)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the dashboard's search", err.Error())
		return
	}
	view := map[string]any{"type": client.ViewTypeDashboard}
	setDashboardView(view, &plan, searchID, state)
	created, err := r.client.CreateView(ctx, view)
	if err != nil {
		resp.Diagnostics.AddError("Error creating dashboard", err.Error())
		return
	}
	id, _ := created["id"].(string)
	if id == "" {
		resp.Diagnostics.AddError("Error creating dashboard", "Graylog returned no ID for the created dashboard.")
		return
	}
	plan.ID = types.StringValue(id)
	plan.SearchID = types.StringValue(searchID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func setDashboardView(view map[string]any, plan *dashboardResourceModel, searchID string, state map[string]any) {
	view["title"] = plan.Title.ValueString()
	view["summary"] = plan.Summary.ValueString()
	view["description"] = plan.Description.ValueString()
	view["search_id"] = searchID
	view["state"] = state
}

func (r *dashboardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dashboardResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	view, err := r.client.GetView(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading dashboard", fmt.Sprintf("Could not read dashboard %s: %s", id, err))
		return
	}
	if view == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if view["type"] != client.ViewTypeDashboard {
		resp.Diagnostics.AddError("Not a dashboard", fmt.Sprintf("View %s is of type %v, not %s: it's a saved search, not a dashboard.", id, view["type"], client.ViewTypeDashboard))
		return
	}
	searchID, _ := view["search_id"].(string)
	search, err := r.client.GetSearch(ctx, searchID)
	if err != nil || search == nil {
		resp.Diagnostics.AddError("Error reading dashboard", fmt.Sprintf("Could not read search %s of dashboard %s: %v", searchID, id, err))
		return
	}
	delete(search, "id")
	viewState, _ := view["state"].(map[string]any)

	encodedSearch, err1 := json.Marshal(filterToReference(search, state.Search, func() (map[string]bool, bool) { return nonNullKeys(search), true }))
	encodedState, err2 := json.Marshal(filterToReference(viewState, state.State, func() (map[string]bool, bool) { return nonNullKeys(viewState), true }))
	if err1 != nil || err2 != nil {
		resp.Diagnostics.AddError("Error encoding dashboard", fmt.Sprint(err1, err2))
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

func (r *dashboardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior dashboardResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	search, state := decodeDashboard(&plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := prior.ID.ValueString()
	// The view is updated from what Graylog has, to keep its owner,
	// creation date and the properties this resource doesn't manage.
	view, err := r.client.GetView(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading dashboard", fmt.Sprintf("Could not read dashboard %s: %s", id, err))
		return
	}
	if view == nil {
		resp.Diagnostics.AddError("Dashboard not found", fmt.Sprintf("Dashboard %s was deleted outside Terraform; run terraform apply again to recreate it.", id))
		return
	}
	searchID := prior.SearchID.ValueString()
	if !sameJSON(plan.Search.ValueString(), prior.Search.ValueString()) {
		if searchID, err = r.client.CreateSearch(ctx, search); err != nil {
			resp.Diagnostics.AddError("Error creating the dashboard's search", err.Error())
			return
		}
	}
	setDashboardView(view, &plan, searchID, state)
	if _, err := r.client.UpdateView(ctx, id, view); err != nil {
		resp.Diagnostics.AddError("Error updating dashboard", fmt.Sprintf("Could not update dashboard %s: %s", id, err))
		return
	}
	plan.ID = prior.ID
	plan.SearchID = types.StringValue(searchID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *dashboardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dashboardResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteView(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting dashboard", fmt.Sprintf("Could not delete dashboard %s: %s", state.ID.ValueString(), err))
	}
}

func (r *dashboardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
