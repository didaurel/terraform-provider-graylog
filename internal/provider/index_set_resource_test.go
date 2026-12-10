package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccIndexSetResource(t *testing.T) {
	resourceName := "graylog_index_set.test"
	title := acctest.RandomWithPrefix("tf-acc-index-set")
	prefix := acctest.RandomWithPrefix("tf-acc-index")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccIndexSetResourceConfig(title, prefix, "Created by an acceptance test", 20),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "index_prefix", prefix),
					resource.TestCheckResourceAttr(resourceName, "description", "Created by an acceptance test"),
					resource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "20"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "writable"),
				),
			},
			// ImportState — delete_indices_on_destroy is Terraform-only,
			// Graylog never returns it, so it can't be verified post-import
			// (same category as graylog_user's write-only "password").
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"delete_indices_on_destroy"},
			},
			// Update + Read (max_number_of_indices is one of the few fields
			// that doesn't force replacement — index_prefix does, see schema)
			{
				Config: testAccProviderConfig() + testAccIndexSetResourceConfig(title, prefix, "Updated description", 10),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
					resource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "10"),
				),
			},
		},
	})
}

// testAccCheckIndexSetDestroy verifies every graylog_index_set in the
// test's final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckIndexSetDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_index_set" {
			continue
		}
		indexSet, err := testAccClient().GetIndexSet(context.Background(), rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking index set %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if indexSet != nil {
			return fmt.Errorf("index set %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccIndexSetResourceConfig(title, prefix, description string, maxNumberOfIndices int) string {
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = %q
  description = %q

  index_prefix   = %q
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = %d

  # Keeps the test fully self-cleaning (defaults to false otherwise)
  delete_indices_on_destroy = true
}
`, title, description, prefix, maxNumberOfIndices)
}
