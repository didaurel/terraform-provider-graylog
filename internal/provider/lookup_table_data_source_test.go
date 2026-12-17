package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccLookupTableDataSource covers both lookup paths (title and id),
// same reasoning as graylog_stream's data source: lookup table titles
// aren't enforced unique by Graylog either.
func TestAccLookupTableDataSource(t *testing.T) {
	// No hyphen, same precaution as the lookup table resource's own test
	// (used verbatim in csvfile's "path" config, and as the basis for
	// name/title below).
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_lookup_table_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupTableDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccLookupTableResourceConfig(name, "Created for the lookup table data source acceptance test") + `
data "graylog_lookup_table" "by_title" {
  title = graylog_lookup_table.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_lookup_table.by_title", "id", "graylog_lookup_table.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccLookupTableResourceConfig(name, "Created for the lookup table data source acceptance test") + `
data "graylog_lookup_table" "by_id" {
  id = graylog_lookup_table.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_lookup_table.by_id", "title", "graylog_lookup_table.test", "title"),
					resource.TestCheckResourceAttrPair("data.graylog_lookup_table.by_id", "cache_id", "graylog_lookup_cache.test", "id"),
					resource.TestCheckResourceAttrPair("data.graylog_lookup_table.by_id", "data_adapter_id", "graylog_lookup_data_adapter.test", "id"),
				),
			},
		},
	})
}
