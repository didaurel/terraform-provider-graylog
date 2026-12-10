package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccStreamRuleResource(t *testing.T) {
	resourceName := "graylog_stream_rule.test"
	base := acctest.RandomWithPrefix("tf-acc-stream-rule")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamRuleDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccStreamRuleResourceConfig(base, "facility", 1, "audit", false, "Created by an acceptance test"),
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
				Config: testAccProviderConfig() + testAccStreamRuleResourceConfig(base, "facility", 1, "updated", true, "Updated description"),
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

// testAccCheckStreamRuleDestroy verifies every graylog_stream_rule in the
// test's final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckStreamRuleDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_stream_rule" {
			continue
		}
		rule, err := testAccClient().GetStreamRule(context.Background(), rs.Primary.Attributes["stream_id"], rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking stream rule %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if rule != nil {
			return fmt.Errorf("stream rule %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccStreamRuleResourceConfig(base, field string, ruleType int, value string, inverted bool, description string) string {
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = "%[1]s-index-set"
  description = "Index set used by the stream rule acceptance test"

  index_prefix   = "%[1]s-index"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20

  delete_indices_on_destroy = true
}

resource "graylog_stream" "test" {
  title       = "%[1]s-stream"
  description = "Stream used by the stream rule acceptance test"

  index_set_id                       = graylog_index_set.test.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}

resource "graylog_stream_rule" "test" {
  stream_id = graylog_stream.test.id

  field       = %[2]q
  type        = %[3]d
  value       = %[4]q
  inverted    = %[5]t
  description = %[6]q
}
`, base, field, ruleType, value, inverted, description)
}
