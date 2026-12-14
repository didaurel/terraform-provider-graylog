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

func TestAccLookupDataAdapterResource(t *testing.T) {
	resourceName := "graylog_lookup_data_adapter.test"
	// No hyphen, same precaution as graylog_grok_pattern's name (unverified
	// either way for lookup adapter names, cheap to avoid regardless).
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_adapter"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupDataAdapterDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceConfig(name, "/tmp/tf-acc-lookup.csv"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "custom_error_ttl_enabled", "false"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update (config changes, full replace) + Read
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceConfig(name, "/tmp/tf-acc-lookup-2.csv"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
}

// testAccCheckLookupDataAdapterDestroy verifies every
// graylog_lookup_data_adapter in the test's final state is actually gone
// from Graylog, not just absent from Terraform state.
func testAccCheckLookupDataAdapterDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_lookup_data_adapter" {
			continue
		}
		adapter, err := testAccClient().GetDataAdapter(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking data adapter %s was destroyed: %w", rs.Primary.ID, err)
		}
		if adapter != nil {
			return fmt.Errorf("data adapter %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccLookupDataAdapterResourceConfig(name, path string) string {
	return fmt.Sprintf(`
resource "graylog_lookup_data_adapter" "test" {
  title       = %[1]q
  description = "Created by an acceptance test"
  name        = %[1]q

  config = jsonencode({
    type                    = "csvfile"
    path                    = %[2]q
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
`, name, path)
}
