package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccIndexSetTemplateDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-ds-index-set-template")
	config := testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_index_set_template" "test" {
  title                 = %q
  description           = "Created by an acceptance test"
  shards                = 2
  replicas              = 0
  index_analyzer        = "standard"
  rotation_strategy     = "count"
  rotation_max_docs     = 1000000
  max_number_of_indices = 5
}

data "graylog_index_set_template" "by_id" {
  id = graylog_index_set_template.test.id
}

data "graylog_index_set_template" "by_title" {
  title = graylog_index_set_template.test.title
}
`, title)
	check := func(dataSource string) resource.TestCheckFunc {
		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(dataSource, "built_in", "false"),
		}
		for _, attr := range []string{"id", "title", "description", "shards", "replicas", "index_analyzer", "default", "rotation_strategy", "rotation_max_docs", "retention_strategy", "max_number_of_indices"} {
			checks = append(checks, resource.TestCheckResourceAttrPair(dataSource, attr, "graylog_index_set_template.test", attr))
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetTemplateDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					check("data.graylog_index_set_template.by_id"),
					check("data.graylog_index_set_template.by_title"),
				),
			},
		},
	})
}
