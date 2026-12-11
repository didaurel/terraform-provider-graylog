package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccIndexSetDataSource covers both lookup paths added to resolve the
// "title alone is ambiguous" finding: by title (the original behavior)
// and by id (the new, unambiguous alternative — see ConfigValidators on
// indexSetDataSource).
func TestAccIndexSetDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-index-set-ds")
	prefix := acctest.RandomWithPrefix("tf-acc-index-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccIndexSetResourceConfig(title, prefix, "Created for the index set data source acceptance test", 20) + `
data "graylog_index_set" "by_title" {
  title = graylog_index_set.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_index_set.by_title", "id", "graylog_index_set.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccIndexSetResourceConfig(title, prefix, "Created for the index set data source acceptance test", 20) + `
data "graylog_index_set" "by_id" {
  id = graylog_index_set.test.id
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_index_set.by_id", "title", "graylog_index_set.test", "title"),
			},
		},
	})
}
