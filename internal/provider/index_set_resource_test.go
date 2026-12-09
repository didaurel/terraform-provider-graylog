package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccIndexSetResource(t *testing.T) {
	resourceName := "graylog_index_set.test"
	title := "tf-acc-test-index-set"
	prefix := "tf-acc-test-index"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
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
