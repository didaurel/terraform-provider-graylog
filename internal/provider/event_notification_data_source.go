// event_notification_data_source.go - Terraform data source for a single
// Graylog event notification.
//
// Looked up by title OR id — title alone can be ambiguous, since Graylog
// does not enforce notification title uniqueness (see
// GetEventNotificationByTitle). Does not expose secret_configuration (this data
// source has nothing to write), only secret_keys_set — the same
// is_set-derived informational set graylog_event_notification itself
// exposes, so a reader can at least tell whether a secret is configured
// without seeing its value.
//
// Usage in .tf:
//
//	data "graylog_event_notification" "example" {
//	  title = "Ops email"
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
	_ datasource.DataSource                     = &eventNotificationDataSource{}
	_ datasource.DataSourceWithConfigure        = &eventNotificationDataSource{}
	_ datasource.DataSourceWithConfigValidators = &eventNotificationDataSource{}
)

// eventNotificationDataSource implements the graylog_event_notification data source
type eventNotificationDataSource struct {
	client *client.GraylogClient
}

// eventNotificationDataSourceModel maps the schema.
type eventNotificationDataSourceModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Description   types.String         `tfsdk:"description"`
	Type          types.String         `tfsdk:"type"`
	Configuration jsontypes.Normalized `tfsdk:"configuration"`
	SecretKeysSet types.Set            `tfsdk:"secret_keys_set"`
}

func NewEventNotificationDataSource() datasource.DataSource {
	return &eventNotificationDataSource{}
}

// Metadata sets the data source type name: "graylog_event_notification"
func (d *eventNotificationDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_notification"
}

// ConfigValidators requires exactly one of title/id — see package doc
// comment for why title alone can be ambiguous.
func (d *eventNotificationDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("title"),
			path.MatchRoot("id"),
		),
	}
}

// Schema defines the attributes. title/id are both Optional+Computed (see
// ConfigValidators).
func (d *eventNotificationDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fetches information about an existing Graylog event notification, looked up by title or id. Never exposes secret/encrypted config fields (e.g. http-notification-v1's basic_auth) — only secret_keys_set, which tells you which ones are configured without revealing their values.",
		Attributes: map[string]schema.Attribute{
			"title": schema.StringAttribute{
				Description: "Title of the notification to look up. Ambiguous if more than one notification shares this title (Graylog doesn't enforce uniqueness) — use id instead in that case.",
				Optional:    true,
				Computed:    true,
			},
			"id": schema.StringAttribute{
				Description: "Server-assigned notification ID — the unambiguous alternative to title.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the notification",
				Computed:    true,
			},
			"type": schema.StringAttribute{
				Description: "Notification type (e.g. 'http-notification-v1')",
				Computed:    true,
			},
			"configuration": schema.StringAttribute{
				Description: "Notification-type-specific configuration, as a JSON object, excluding secret/encrypted fields",
				CustomType:  jsontypes.NormalizedType{},
				Computed:    true,
			},
			"secret_keys_set": schema.SetAttribute{
				Description: "Which of this notification's secret/encrypted config keys (per client.NotificationSecretKeys) are currently set, without revealing their values",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure receives the API client from the provider
func (d *eventNotificationDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Data Source")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

// Read calls the Graylog API and maps the response to the Terraform state
func (d *eventNotificationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config eventNotificationDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var notification *client.EventNotification
	var err error
	var lookupDescription string

	if !config.ID.IsNull() {
		lookupDescription = fmt.Sprintf("id %q", config.ID.ValueString())
		notification, err = d.client.GetEventNotification(ctx, config.ID.ValueString())
	} else {
		lookupDescription = fmt.Sprintf("title %q", config.Title.ValueString())
		notification, err = d.client.GetEventNotificationByTitle(ctx, config.Title.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading event notification",
			fmt.Sprintf("Could not read notification with %s: %s", lookupDescription, err),
		)
		return
	}

	if notification == nil {
		resp.Diagnostics.AddError(
			"Event notification not found",
			fmt.Sprintf("No event notification with %s exists in Graylog", lookupDescription),
		)
		return
	}

	config.ID = types.StringValue(notification.ID)
	config.Title = types.StringValue(notification.Title)
	config.Description = types.StringValue(notification.Description)

	notifType, _ := notification.Config["type"].(string)
	config.Type = types.StringValue(notifType)

	secretKeys := client.NotificationSecretKeys(notifType)
	public := make(map[string]interface{}, len(notification.Config))
	var setKeys []string
	for k, v := range notification.Config {
		if k == "type" {
			continue
		}
		if secretKeys[k] {
			if m, ok := v.(map[string]interface{}); ok {
				if isSet, _ := m["is_set"].(bool); isSet {
					setKeys = append(setKeys, k)
				}
			}
			continue
		}
		public[k] = v
	}
	// config.Configuration is still null here (Computed-only, nothing for the
	// caller to have set) — filterToReference always falls back to
	// client.NotificationConfigKeys, same as an import's first Read (see
	// that function's doc comment in config_filter.go).
	public = filterToReference(public, config.Configuration, func() (map[string]bool, bool) {
		return client.NotificationConfigKeys(notifType)
	})

	configJSON, err := json.Marshal(public)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding configuration", err.Error())
		return
	}
	config.Configuration = jsontypes.NewNormalizedValue(string(configJSON))

	secretKeysSet, diags := types.SetValueFrom(ctx, types.StringType, setKeys)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.SecretKeysSet = secretKeysSet

	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
