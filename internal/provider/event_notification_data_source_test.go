package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccEventNotificationDataSource proves the data source resolves a
// real notification by title (and by id) and surfaces type/config
// correctly, without ever exposing a secret value.
func TestAccEventNotificationDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-notification-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceConfig(title, "https://example.com/webhook") + `
data "graylog_event_notification" "by_title" {
  title = graylog_event_notification.test.title
}

data "graylog_event_notification" "by_id" {
  id = graylog_event_notification.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_event_notification.by_title", "id", "graylog_event_notification.test", "id"),
					resource.TestCheckResourceAttrPair("data.graylog_event_notification.by_id", "title", "graylog_event_notification.test", "title"),
					resource.TestCheckResourceAttr("data.graylog_event_notification.by_title", "type", "http-notification-v1"),
					resource.TestCheckResourceAttr("data.graylog_event_notification.by_title", "secret_keys_set.#", "0"),
				),
			},
		},
	})
}
