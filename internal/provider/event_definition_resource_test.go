package provider

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

func TestAccEventDefinitionResource(t *testing.T) {
	resourceName := "graylog_event_definition.test"
	title := acctest.RandomWithPrefix("tf-acc-eventdef")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventDefinitionDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceConfig(title, 2, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "aggregation-v1"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// ImportState. "configuration" is excluded from the comparison: an
			// import's first Read has no model to reference (see
			// filterToReference's doc comment), so it falls back to
			// client.EventDefinitionConfigKeys' full key list rather
			// than this resource's own narrower config — producing
			// extra keys (use_cron_scheduling, filters, ...) that
			// don't match the pre-import state, even though both are
			// functionally equivalent and the next real apply
			// reconciles them to the user's actual config.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"configuration"},
			},
			// Update (priority + enabled toggled to false)
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceConfig(title, 3, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "priority", "3"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "false"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Removing "enabled" entirely (not re-setting it to true)
			// must revert to the schema's Default, not silently keep
			// the prior false value — this is exactly the
			// Optional+Computed-without-Default footgun: without a
			// Default, Terraform would carry the old state value
			// forward forever on a null config value. See this
			// resource's "enabled"/"alert"/
			// notification_grace_period_ms/notification_backlog_size
			// schema attributes.
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceConfigNoState(title, 3),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

// TestAccEventDefinitionResourceWithNotification proves a
// graylog_event_notification can be attached by ID, and that config's
// extra, Graylog-injected default keys (filters, query_parameters,
// stream_categories, cron_* — confirmed empirically to be echoed back
// even though this test never sets them) don't produce a perpetual
// diff — the entire point of filterToReference.
func TestAccEventDefinitionResourceWithNotification(t *testing.T) {
	eventDefResourceName := "graylog_event_definition.with_notification"
	title := acctest.RandomWithPrefix("tf-acc-eventdef-notif")
	notifTitle := acctest.RandomWithPrefix("tf-acc-eventdef-notif-target")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventDefinitionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceWithNotificationConfig(title, notifTitle),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(eventDefResourceName, "title", title),
					resource.TestCheckResourceAttr(eventDefResourceName, "notifications.#", "1"),
					resource.TestCheckResourceAttrPair(eventDefResourceName, "notifications.0.notification_id", "graylog_event_notification.target", "id"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

// TestAccEventDefinitionResourceWithThreshold proves a real threshold
// alert round-trips cleanly: a non-empty "series" (naming a metric via
// its registered aggregation_functions type) paired with a "conditions"
// expression referencing that series by id via "number-ref" — both
// confirmed empirically, 2026-12-12, to be accepted and echoed back
// verbatim (no server-injected padding on these two keys specifically).
func TestAccEventDefinitionResourceWithThreshold(t *testing.T) {
	resourceName := "graylog_event_definition.threshold"
	title := acctest.RandomWithPrefix("tf-acc-eventdef-threshold")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventDefinitionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceThresholdConfig(title),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// See TestAccEventDefinitionResource's ImportState step for
			// why "configuration" is excluded here too.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"configuration"},
			},
		},
	})
}

// TestAccEventDefinitionResourceWithCron proves cron scheduling
// round-trips: use_cron_scheduling/cron_expression/cron_timezone are
// set explicitly (a 6-field Quartz expression, seconds first — see
// eventDefinitionConfigKeys' doc comment) alongside search_within_ms
// and execute_every_ms, which stay required even in cron mode
// (confirmed empirically, 2026-12-13).
func TestAccEventDefinitionResourceWithCron(t *testing.T) {
	resourceName := "graylog_event_definition.cron"
	title := acctest.RandomWithPrefix("tf-acc-eventdef-cron")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventDefinitionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceCronConfig(title),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// See TestAccEventDefinitionResource's ImportState step for
			// why "configuration" is excluded here too.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"configuration"},
			},
		},
	})
}

func testAccCheckEventDefinitionDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_event_definition" {
			continue
		}
		def, err := testAccClient().GetEventDefinition(context.Background(), rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking event definition %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if def != nil {
			return fmt.Errorf("event definition %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccEventDefinitionResourceConfigNoState(title string, priority int) string {
	return fmt.Sprintf(`
resource "graylog_event_definition" "test" {
  title    = %q
  priority = %d
  type     = "aggregation-v1"

  configuration = jsonencode({
    query            = ""
    streams          = []
    group_by         = []
    series           = []
    search_within_ms = 60000
    execute_every_ms = 60000
    event_limit      = 100
  })

  notifications = []
}
`, title, priority)
}

func testAccEventDefinitionResourceConfig(title string, priority int, enabled bool) string {
	return fmt.Sprintf(`
resource "graylog_event_definition" "test" {
  title    = %q
  priority = %d
  enabled  = %t
  type     = "aggregation-v1"

  configuration = jsonencode({
    query            = ""
    streams          = []
    group_by         = []
    series           = []
    search_within_ms = 60000
    execute_every_ms = 60000
    event_limit      = 100
  })

  notifications = []
}
`, title, priority, enabled)
}

func testAccEventDefinitionResourceThresholdConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_definition" "threshold" {
  title    = %q
  priority = 2
  enabled  = false
  type     = "aggregation-v1"

  configuration = jsonencode({
    query    = ""
    streams  = []
    group_by = []
    series = [
      {
        type  = "count"
        id    = "error-count"
        field = null
      }
    ]
    conditions = {
      expression = {
        expr = ">"
        left = {
          expr = "number-ref"
          ref  = "error-count"
        }
        right = {
          expr  = "number"
          value = 100
        }
      }
    }
    search_within_ms = 60000
    execute_every_ms = 60000
    event_limit      = 100
  })

  notifications = []
}
`, title)
}

func testAccEventDefinitionResourceCronConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_definition" "cron" {
  title    = %q
  priority = 2
  enabled  = false
  type     = "aggregation-v1"

  configuration = jsonencode({
    query                = ""
    streams              = []
    group_by             = []
    series               = []
    use_cron_scheduling  = true
    cron_expression      = "0 */5 * * * ?"
    cron_timezone        = "UTC"
    search_within_ms     = 60000
    execute_every_ms     = 60000
    event_limit          = 100
  })

  notifications = []
}
`, title)
}

func testAccEventDefinitionResourceWithNotificationConfig(title, notifTitle string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "target" {
  title = %q
  type  = "http-notification-v1"

  configuration = jsonencode({
    url                   = "https://example.invalid/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })
}

resource "graylog_event_definition" "with_notification" {
  title    = %q
  priority = 2
  enabled  = false
  type     = "aggregation-v1"

  configuration = jsonencode({
    query            = ""
    streams          = []
    group_by         = []
    series           = []
    search_within_ms = 60000
    execute_every_ms = 60000
    event_limit      = 100
  })

  notifications = [
    {
      notification_id = graylog_event_notification.target.id
    }
  ]
}
`, notifTitle, title)
}

// TestAccEventDefinitionResourceNestedPadding checks that Graylog's
// padding INSIDE nested config objects causes no diff: a "count" series
// written without "field" comes back with "field": null, and an "avg"
// series without "whole_number" comes back with "whole_number": false
// (confirmed empirically, 2026-12-24). Guards the recursive filtering in
// filterMapToReference: with top-level filtering only, this failed the
// apply with "Provider produced inconsistent result".
func TestAccEventDefinitionResourceNestedPadding(t *testing.T) {
	resourceName := "graylog_event_definition.nested"
	title := acctest.RandomWithPrefix("tf-acc-eventdef-nested")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventDefinitionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceNestedPaddingConfig(title),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func testAccEventDefinitionResourceNestedPaddingConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_definition" "nested" {
  title    = %q
  priority = 2
  enabled  = false
  type     = "aggregation-v1"

  configuration = jsonencode({
    query    = ""
    streams  = []
    group_by = ["source"]
    series = [
      { type = "count", id = "c1" },
      { type = "avg", id = "a1", field = "took_ms" },
    ]
    conditions = {
      expression = {
        expr  = ">"
        left  = { expr = "number-ref", ref = "c1" }
        right = { expr = "number", value = 100 }
      }
    }
    search_within_ms = 60000
    execute_every_ms = 60000
    event_limit      = 100
  })

  notifications = []
}
`, title)
}

func TestNotificationHandlersToClient(t *testing.T) {
	models := []eventDefinitionNotificationHandlerModel{
		{NotificationID: types.StringValue("n1"), NotificationParameters: jsontypes.NewNormalizedNull()},
		{NotificationID: types.StringValue("n2"), NotificationParameters: jsontypes.NewNormalizedValue("")},
		{NotificationID: types.StringValue("n3"), NotificationParameters: jsontypes.NewNormalizedValue(`{"severity":"high","count":2}`)},
	}
	got, err := notificationHandlersToClient(models)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	// Null and "" both mean "no parameters": omitted from the request.
	want := []client.EventDefinitionNotificationHandler{
		{NotificationID: "n1"},
		{NotificationID: "n2"},
		{NotificationID: "n3", NotificationParameters: map[string]interface{}{"severity": "high", "count": float64(2)}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("notificationHandlersToClient() = %#v, want %#v", got, want)
	}

	t.Run("no handlers", func(t *testing.T) {
		// Sent as [] rather than null.
		got, err := notificationHandlersToClient(nil)
		if err != nil || got == nil || len(got) != 0 {
			t.Errorf("got %#v, %v; want an empty non-nil slice", got, err)
		}
	})

	t.Run("invalid parameters", func(t *testing.T) {
		_, err := notificationHandlersToClient([]eventDefinitionNotificationHandlerModel{
			{NotificationID: types.StringValue("n1"), NotificationParameters: jsontypes.NewNormalizedValue(`["not","an","object"]`)},
		})
		if err == nil {
			t.Fatal("expected an error for a JSON array")
		}
	})

	t.Run("null parameters", func(t *testing.T) {
		_, err := notificationHandlersToClient([]eventDefinitionNotificationHandlerModel{
			{NotificationID: types.StringValue("n1"), NotificationParameters: jsontypes.NewNormalizedValue(`null`)},
		})
		if err == nil || err.Error() != "notification_parameters must be a JSON object, not null" {
			t.Fatalf("error = %v, want the null error", err)
		}
	})
}

func TestNotificationHandlersToModel(t *testing.T) {
	got, diags := notificationHandlersToModel([]client.EventDefinitionNotificationHandler{
		{NotificationID: "n1"},
		{NotificationID: "n2", NotificationParameters: map[string]interface{}{"severity": "high"}},
	})
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	want := []eventDefinitionNotificationHandlerModel{
		{NotificationID: types.StringValue("n1"), NotificationParameters: jsontypes.NewNormalizedNull()},
		{NotificationID: types.StringValue("n2"), NotificationParameters: jsontypes.NewNormalizedValue(`{"severity":"high"}`)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("notificationHandlersToModel() = %#v, want %#v", got, want)
	}

	t.Run("unencodable parameters", func(t *testing.T) {
		_, diags := notificationHandlersToModel([]client.EventDefinitionNotificationHandler{
			{NotificationID: "n1", NotificationParameters: map[string]interface{}{"bad": make(chan int)}},
		})
		if !diags.HasError() {
			t.Fatal("expected an error diagnostic")
		}
	})
}
