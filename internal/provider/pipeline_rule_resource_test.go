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

func TestAccPipelineRuleResource(t *testing.T) {
	resourceName := "graylog_pipeline_rule.test"
	// Graylog titles are stored as identifiers in GRL source too (rule
	// "<title>" ...) — same "no hyphen" reasoning as graylog_grok_pattern's
	// name, kept consistent here even though titles aren't validated the
	// same way, to avoid an unrelated acctest flake.
	title := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline_rule"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineRuleDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfig(title, "Created by an acceptance test"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "description", "Created by an acceptance test"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "created_at"),
					resource.TestCheckResourceAttrSet(resourceName, "modified_at"),
					resource.TestCheckResourceAttr(resourceName, "scope", "DEFAULT"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update (description) + Read
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfig(title, "Updated description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
				),
			},
			// Removing description entirely clears it to null server-side
			// (confirmed empirically) — prove the provider surfaces that
			// correctly instead of carrying the old value forward.
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfigNoDescription(title),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "description"),
				),
			},
		},
	})
}

// testAccCheckPipelineRuleDestroy verifies every graylog_pipeline_rule in
// the test's final state is actually gone from Graylog, not just absent
// from Terraform state.
func testAccCheckPipelineRuleDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_pipeline_rule" {
			continue
		}
		rule, err := testAccClient().GetPipelineRule(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking pipeline rule %s was destroyed: %w", rs.Primary.ID, err)
		}
		if rule != nil {
			return fmt.Errorf("pipeline rule %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccPipelineRuleResourceConfig(title, description string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline_rule" "test" {
  title       = %q
  description = %q
  source      = "rule \"%s\"\nwhen\n  true\nthen\nend"
}
`, title, description, title)
}

func testAccPipelineRuleResourceConfigNoDescription(title string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline_rule" "test" {
  title  = %q
  source = "rule \"%s\"\nwhen\n  true\nthen\nend"
}
`, title, title)
}
