package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccLookupCacheResource(t *testing.T) {
	resourceName := "graylog_lookup_cache.test"
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_cache"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupCacheDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccLookupCacheResourceConfig(name, 1000),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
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
				Config: testAccProviderConfig() + testAccLookupCacheResourceConfig(name, 2000),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(resourceName, "configuration", regexp.MustCompile(`"max_size":\s*2000\b`)),
				),
			},
		},
	})
}

// testAccCheckLookupCacheDestroy verifies every graylog_lookup_cache in
// the test's final state is actually gone from Graylog, not just absent
// from Terraform state.
func testAccCheckLookupCacheDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_lookup_cache" {
			continue
		}
		cache, err := testAccClient().GetCache(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking cache %s was destroyed: %w", rs.Primary.ID, err)
		}
		if cache != nil {
			return fmt.Errorf("cache %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccLookupCacheResourceConfig(name string, maxSize int) string {
	// Deliberately minimal — only the keys guava_cache actually requires
	// (confirmed via a real 400 "Missing required properties" error).
	// Graylog pads the response with extra null-valued keys
	// (expire_after_write_unit, ignore_null, ttl_empty, ttl_empty_unit);
	// writing them here too would hide the filterToReference regression
	// this minimal config is meant to catch.
	return fmt.Sprintf(`
resource "graylog_lookup_cache" "test" {
  title       = %[1]q
  description = "Created by an acceptance test"
  name        = %[1]q

  configuration = jsonencode({
    type                     = "guava_cache"
    max_size                 = %[2]d
    expire_after_access      = 60
    expire_after_access_unit = "SECONDS"
    expire_after_write       = 0
  })
}
`, name, maxSize)
}
