// event_definition_data_source.go - Terraform data source for a single
// Graylog event definition.
//
// Looked up by title OR id — title alone can be ambiguous, since Graylog
// does not enforce event definition title uniqueness (see
// GetEventDefinitionByTitle).
//
// Usage in .tf:
//
//	data "graylog_event_definition" "example" {
//	  title = "High CPU usage"
//	}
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

// Compile-time interface checks
var (
	_ datasource.DataSource                     = &eventDefinitionDataSource{}
	_ datasource.DataSourceWithConfigure        = &eventDefinitionDataSource{}
	_ datasource.DataSourceWithConfigValidators = &eventDefinitionDataSource{}
)

// eventDefinitionDataSource implements the graylog_event_definition data source
type eventDefinitionDataSource struct {
	client *client.GraylogClient
}

// eventDefinitionDataSourceModel maps the schema. Notifications reuses
// eventDefinitionNotificationHandlerModel (event_definition_resource.go)
// and notificationHandlersToModel — that type/function are plain,
// resource-agnostic mapping helpers, not tied to the resource itself.
type eventDefinitionDataSourceModel struct {
	ID                        types.String                              `tfsdk:"id"`
	Title                     types.String                              `tfsdk:"title"`
	Description               types.String                              `tfsdk:"description"`
	Type                      types.String                              `tfsdk:"type"`
	Priority                  types.Int64                               `tfsdk:"priority"`
	Alert                     types.Bool                                `tfsdk:"alert"`
	Enabled                   types.Bool                                `tfsdk:"enabled"`
	NotificationGracePeriodMs types.Int64                               `tfsdk:"notification_grace_period_ms"`
	NotificationBacklogSize   types.Int64                               `tfsdk:"notification_backlog_size"`
	Notifications             []eventDefinitionNotificationHandlerModel `tfsdk:"notifications"`
	Configuration             jsontypes.Normalized                      `tfsdk:"configuration"`
}

func NewEventDefinitionDataSource() datasource.DataSource {
	return &eventDefinitionDataSource{}
}

// Metadata sets the data source type name: "graylog_event_definition"
func (d *eventDefinitionDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_definition"
}

// ConfigValidators requires exactly one of title/id — see package doc
// comment for why title alone can be ambiguous.
func (d *eventDefinitionDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

// Schema defines the attributes. title/id are both Optional+Computed (see
// ConfigValidators).
func (d *eventDefinitionDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog event definition, looked up by title or id",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the event definition to look up. Ambiguous if more than one definition shares this title (Graylog doesn't enforce uniqueness) — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned event definition ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the event definition",
				Computed:    true,
			},
			"type": schema.StringAttribute{
				Description: "Processor type (e.g. 'aggregation-v1')",
				Computed:    true,
			},
			"configuration": schema.StringAttribute{
				Description: "Processor-type-specific condition configuration, as a JSON object, excluding 'type'",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
			},
			"priority": schema.Int64Attribute{
				Description: "Event priority",
				Computed:    true,
			},
			"alert": schema.BoolAttribute{
				Description: "Whether this event definition represents an alert",
				Computed:    true,
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the definition is scheduled to actually run (Graylog's ENABLED/DISABLED state)",
				Computed:    true,
			},
			"notification_grace_period_ms": schema.Int64Attribute{
				Description: "Minimum time (ms) between two notifications for the same event key",
				Computed:    true,
			},
			"notification_backlog_size": schema.Int64Attribute{
				Description: "Number of messages included as context in a firing notification",
				Computed:    true,
			},
			"notifications": schema.ListNestedAttribute{
				Description: "Notifications (graylog_event_notification, by ID) fired when this definition's condition matches",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"notification_id": schema.StringAttribute{
							Description: "ID of the graylog_event_notification fired.",
							Computed:    true,
						},
						"notification_parameters": schema.StringAttribute{
							Description: "Per-definition override parameters for the notification, as a JSON object",
							CustomType:  jsontypes.NormalizedType{},
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *eventDefinitionDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *eventDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config eventDefinitionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var definition *client.EventDefinition
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		definition, err = d.client.GetEventDefinition(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		definition, err = d.client.GetEventDefinitionByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading event definition",
			fmt.Sprintf("Could not read event definition with %s: %s", lookupDescription, err),
		)
		return
	}

	if definition == nil {
		resp.Diagnostics.AddError(
			"Event definition not found",
			fmt.Sprintf("No event definition with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(definition.ID)
	config.Title = types.StringValue(definition.Title)
	config.Description = types.StringValue(definition.Description)
	config.Priority = types.Int64Value(definition.Priority)
	config.Alert = types.BoolValue(definition.Alert)
	enabled, stateDiags := eventDefinitionEnabled(definition)
	resp.Diagnostics.Append(stateDiags...)
	config.Enabled = enabled
	config.NotificationGracePeriodMs = types.Int64Value(definition.NotificationSettings.GracePeriodMs)
	config.NotificationBacklogSize = types.Int64Value(definition.NotificationSettings.BacklogSize)

	notifications, notifDiags := notificationHandlersToModel(definition.Notifications)
	resp.Diagnostics.Append(notifDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Notifications = notifications

	processorType, _ := definition.Config["type"].(string)
	config.Type = types.StringValue(processorType)

	// config.Configuration is still null here (Computed-only) — filterToReference
	// always falls back to client.EventDefinitionConfigKeys, same as an
	// import's first Read (see that function's doc comment in
	// config_filter.go).
	filtered := filterToReference(definition.Config, config.Configuration, func() (map[string]bool, bool) {
		return client.EventDefinitionConfigKeys(processorType)
	})
	configJSON, err := json.Marshal(filtered)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding configuration", err.Error())
		return
	}
	config.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
