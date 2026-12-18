package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccEventDefinitionDataSource proves the data source resolves a
// real event definition by title (and by id) and surfaces type/priority/
// state/notifications correctly.
func TestAccEventDefinitionDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-eventdef-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventDefinitionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventDefinitionResourceConfig(title, 2, "ENABLED") + `
data "graylog_event_definition" "by_title" {
  title = graylog_event_definition.test.title
}

data "graylog_event_definition" "by_id" {
  id = graylog_event_definition.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_event_definition.by_title", "id", "graylog_event_definition.test", "id"),
					resource.TestCheckResourceAttrPair("data.graylog_event_definition.by_id", "title", "graylog_event_definition.test", "title"),
					resource.TestCheckResourceAttr("data.graylog_event_definition.by_title", "type", "aggregation-v1"),
					resource.TestCheckResourceAttr("data.graylog_event_definition.by_title", "priority", "2"),
					resource.TestCheckResourceAttr("data.graylog_event_definition.by_title", "state", "ENABLED"),
					resource.TestCheckResourceAttr("data.graylog_event_definition.by_title", "notifications.#", "0"),
				),
			},
		},
	})
}
