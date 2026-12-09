package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccStreamRuleResource(t *testing.T) {
	resourceName := "graylog_stream_rule.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccStreamRuleResourceConfig("facility", 1, "audit", false, "Created by an acceptance test"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "field", "facility"),
					resource.TestCheckResourceAttr(resourceName, "type", "1"),
					resource.TestCheckResourceAttr(resourceName, "value", "audit"),
					resource.TestCheckResourceAttr(resourceName, "inverted", "false"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "stream_id"),
				),
			},
			// ImportState — composite ID (stream_id/rule_id), see
			// stream_rule_resource.go's ImportState.
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccStreamRuleImportStateIDFunc(resourceName),
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccStreamRuleResourceConfig("facility", 1, "updated", true, "Updated description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "value", "updated"),
					resource.TestCheckResourceAttr(resourceName, "inverted", "true"),
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
				),
			},
		},
	})
}

// testAccStreamRuleImportStateIDFunc builds the "stream_id/rule_id"
// composite import ID from the previous step's state.
func testAccStreamRuleImportStateIDFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		return fmt.Sprintf("%s/%s", rs.Primary.Attributes["stream_id"], rs.Primary.Attributes["id"]), nil
	}
}

func testAccStreamRuleResourceConfig(field string, ruleType int, value string, inverted bool, description string) string {
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = "tf-acc-test-stream-rule-index-set"
  description = "Index set used by the stream rule acceptance test"

  index_prefix   = "tf-acc-test-stream-rule-index"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20

  delete_indices_on_destroy = true
}

resource "graylog_stream" "test" {
  title       = "tf-acc-test-stream-rule-stream"
  description = "Stream used by the stream rule acceptance test"

  index_set_id                       = graylog_index_set.test.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}

resource "graylog_stream_rule" "test" {
  stream_id = graylog_stream.test.id

  field       = %q
  type        = %d
  value       = %q
  inverted    = %t
  description = %q
}
`, field, ruleType, value, inverted, description)
}
