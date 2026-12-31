// view_data_source.go - Terraform data sources for Graylog dashboards and
// saved searches
//
// Both are views (see view_resource.go), looked up by title or id:
//
//	data "graylog_dashboard" "ops" {
//	  title = "Operations"
//	}
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ datasource.DataSource                     = &viewDataSource{}
	_ datasource.DataSourceWithConfigure        = &viewDataSource{}
	_ datasource.DataSourceWithConfigValidators = &viewDataSource{}
)

type viewDataSource struct {
	client *client.GraylogClient
	kind   viewKind
}

func NewDashboardDataSource() datasource.DataSource {
	return &viewDataSource{kind: dashboardKind}
}

func NewSavedSearchDataSource() datasource.DataSource {
	return &viewDataSource{kind: savedSearchKind}
}

func (d *viewDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.kind.typeName
}

func (d *viewDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("title"), path.MatchRoot("id")),
	}
}

func (d *viewDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: fmt.Sprintf("Fetches a Graylog %[1]s by title or id, with its search and state as the JSON graylog_%[2]s takes.", d.kind.noun, d.kind.typeName),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: fmt.Sprintf("The %s's ID: the alternative to title.", d.kind.noun),
				Optional:    true,
				Computed:    true,
			},
			"title": schema.StringAttribute{
				Description: fmt.Sprintf("Title of the %[1]s to look up, matched exactly. Graylog doesn't enforce unique titles: if several %[1]ss have it, the lookup fails, and id must be used instead.", d.kind.noun),
				Optional:    true,
				Computed:    true,
			},
			"summary":     schema.StringAttribute{Description: "Short summary.", Computed: true},
			"description": schema.StringAttribute{Description: "Description.", Computed: true},
			"search": schema.StringAttribute{
				Description: "The search, as a JSON object: queries, each with its id, query, timerange and search_types.",
				Computed:    true,
				CustomType:  jsontypes.NormalizedType{},
			},
			"state": schema.StringAttribute{
				Description: "The view state, as a JSON object keyed by query id: widgets, positions, titles and widget_mapping.",
				Computed:    true,
				CustomType:  jsontypes.NormalizedType{},
			},
			"search_id": schema.StringAttribute{
				Description: fmt.Sprintf("ID of the search the %s references.", d.kind.noun),
				Computed:    true,
			},
		},
	}
}

func (d *viewDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *viewDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config viewResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	lookup := fmt.Sprintf("id %q", id)
	if config.ID.IsNull() {
		lookup = fmt.Sprintf("title %q", config.Title.ValueString())
		var err error
		id, err = d.client.GetViewIDByTitle(ctx, d.kind.viewType, config.Title.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error reading "+d.kind.noun, fmt.Sprintf("Could not look up %s with %s: %s", d.kind.noun, lookup, err))
			return
		}
	}
	var view map[string]any
	if id != "" {
		var err error
		view, err = d.client.GetView(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Error reading "+d.kind.noun, fmt.Sprintf("Could not read %s with %s: %s", d.kind.noun, lookup, err))
			return
		}
	}
	if view == nil {
		resp.Diagnostics.AddError(strings.ToUpper(d.kind.noun[:1])+d.kind.noun[1:]+" not found", fmt.Sprintf("No %s with %s exists in Graylog", d.kind.noun, lookup))
		return
	}
	if view["type"] != d.kind.viewType {
		other := d.kind.other()
		resp.Diagnostics.AddError("Not a "+d.kind.noun, fmt.Sprintf("View %s is of type %v, not %s: it's a %s (data source graylog_%s), not a %s.",
			id, view["type"], d.kind.viewType, other.noun, other.typeName, d.kind.noun))
		return
	}

	searchID, _ := view["search_id"].(string)
	search, err := d.client.GetSearch(ctx, searchID)
	if err != nil || search == nil {
		resp.Diagnostics.AddError("Error reading "+d.kind.noun, fmt.Sprintf("Could not read search %s of %s %s: %v", searchID, d.kind.noun, id, err))
		return
	}
	delete(search, "id")
	viewState, _ := view["state"].(map[string]any)
	// The same JSON an import puts in graylog_dashboard's state: null
	// properties left out.
	encodedSearch, err1 := json.Marshal(filterToReference(search, jsontypes.NewNormalizedNull(), func() (map[string]bool, bool) { return nonNullKeys(search), true }))
	encodedState, err2 := json.Marshal(filterToReference(viewState, jsontypes.NewNormalizedNull(), func() (map[string]bool, bool) { return nonNullKeys(viewState), true }))
	if err1 != nil || err2 != nil {
		resp.Diagnostics.AddError("Error encoding "+d.kind.noun, fmt.Sprint(err1, err2))
		return
	}

	config.ID = types.StringValue(id)
	config.Title = types.StringValue(stringField(view, "title"))
	config.Summary = types.StringValue(stringField(view, "summary"))
	config.Description = types.StringValue(stringField(view, "description"))
	config.SearchID = types.StringValue(searchID)
	config.Search = jsontypes.NewNormalizedValue(string(encodedSearch))
	config.State = jsontypes.NewNormalizedValue(string(encodedState))
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
