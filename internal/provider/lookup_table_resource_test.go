package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccLookupTableResource(t *testing.T) {
	resourceName := "graylog_lookup_table.test"
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_lookup_table"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupTableDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccLookupTableResourceConfig(name, "Created by an acceptance test"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "cache_id"),
					resource.TestCheckResourceAttrSet(resourceName, "data_adapter_id"),
					resource.TestCheckResourceAttr(resourceName, "default_single_value_type", "NULL"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccLookupTableResourceConfig(name, "Updated description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
				),
			},
		},
	})
}

// testAccCheckLookupTableDestroy verifies every graylog_lookup_table in
// the test's final state is actually gone from Graylog, not just absent
// from Terraform state.
func testAccCheckLookupTableDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_lookup_table" {
			continue
		}
		table, err := testAccClient().GetLookupTable(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking lookup table %s was destroyed: %w", rs.Primary.ID, err)
		}
		if table != nil {
			return fmt.Errorf("lookup table %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccLookupTableResourceConfig(name, description string) string {
	return fmt.Sprintf(`
resource "graylog_lookup_data_adapter" "test" {
  title       = %[1]q
  description = "Adapter used by the lookup table acceptance test"
  name        = "%[1]s_adapter"

  config = jsonencode({
    type                    = "csvfile"
    path                    = "/tmp/%[1]s.csv"
    separator               = ","
    quotechar               = "\""
    key_column              = "key"
    value_column            = "value"
    check_interval          = 60
    case_insensitive_lookup = false
    multi_value_lookup      = false
    cidr_lookup             = false
  })
}

resource "graylog_lookup_cache" "test" {
  title       = %[1]q
  description = "Cache used by the lookup table acceptance test"
  name        = "%[1]s_cache"

  config = jsonencode({
    type                     = "guava_cache"
    max_size                 = 1000
    expire_after_access      = 60
    expire_after_access_unit = "SECONDS"
    expire_after_write       = 0
    expire_after_write_unit  = null
    ignore_null              = null
    ttl_empty                = null
    ttl_empty_unit           = null
  })
}

resource "graylog_lookup_table" "test" {
  title       = %[1]q
  description = %[2]q
  name        = %[1]q

  cache_id        = graylog_lookup_cache.test.id
  data_adapter_id = graylog_lookup_data_adapter.test.id

  default_single_value      = ""
  default_single_value_type = "NULL"
  default_multi_value       = ""
  default_multi_value_type  = "NULL"
}
`, name, description)
}
