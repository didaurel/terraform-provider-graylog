// lookup_cache_data_source.go - Terraform data source for Graylog lookup
// table caches
//
// Looked up by title OR id — title alone is ambiguous, Graylog does not
// enforce cache titles to be unique.
//
// Usage in .tf:
//
//	data "graylog_lookup_cache" "example" {
//	  title = "My cache"
//	}
//
//	# or: data "graylog_lookup_cache" "example" { id = "..." }
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ datasource.DataSource                     = &lookupCacheDataSource{}
	_ datasource.DataSourceWithConfigure        = &lookupCacheDataSource{}
	_ datasource.DataSourceWithConfigValidators = &lookupCacheDataSource{}
)

type lookupCacheDataSource struct {
	client *client.GraylogClient
}

type lookupCacheDataSourceModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Description   types.String         `tfsdk:"description"`
	Name          types.String         `tfsdk:"name"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
}

func NewLookupCacheDataSource() datasource.DataSource {
	return &lookupCacheDataSource{}
}

func (d *lookupCacheDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lookup_cache"
}

func (d *lookupCacheDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

func (d *lookupCacheDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog lookup cache, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the cache to look up. Ambiguous if more than one cache shares this title — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned cache ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the cache",
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Unique name of the cache, referenced by graylog_lookup_table's cache_id (via this data source's id, not this name)",
				Computed:    true,
			},
			"configuration": schema.StringAttribute{
				Description: "Type-specific configuration, as a JSON object. Marked sensitive, same reasoning as graylog_lookup_cache's own configuration attribute.",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
				Sensitive:   true,
			},
		},
	}
}

func (d *lookupCacheDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *lookupCacheDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config lookupCacheDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var cache *client.Cache
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		cache, err = d.client.GetCache(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		cache, err = d.client.GetCacheByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cache",
			fmt.Sprintf("Could not read cache with %s: %s", lookupDescription, err),
		)
		return
	}

	if cache == nil {
		resp.Diagnostics.AddError(
			"Cache not found",
			fmt.Sprintf("No cache with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(cache.ID)
	config.Title = types.StringValue(cache.Title)
	config.Description = types.StringValue(cache.Description)
	config.Name = types.StringValue(cache.Name)

	configJSON, err := json.Marshal(cache.Config)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding configuration", err.Error())
		return
	}
	config.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
