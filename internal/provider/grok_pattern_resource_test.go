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

func TestAccGrokPatternResource(t *testing.T) {
	resourceName := "graylog_grok_pattern.test"
	// Graylog validates a pattern by checking it can be referenced as
	// %{NAME} — a name containing acctest.RandomWithPrefix's default "-"
	// breaks that parsing server-side ("Illegal repetition" 400). Every
	// built-in grok pattern name is uppercase letters/digits/underscore
	// only, so that's the real naming convention to generate within.
	name := strings.ReplaceAll(acctest.RandomWithPrefix("TF_ACC_GROK"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGrokPatternDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccGrokPatternResourceConfig(name, "[a-z]+"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "pattern", "[a-z]+"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckNoResourceAttr(resourceName, "content_pack"),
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
				Config: testAccProviderConfig() + testAccGrokPatternResourceConfig(name, "[a-z0-9]+"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "pattern", "[a-z0-9]+"),
				),
			},
		},
	})
}

// testAccCheckGrokPatternDestroy verifies every graylog_grok_pattern in the
// test's final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckGrokPatternDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_grok_pattern" {
			continue
		}
		pattern, err := testAccClient().GetGrokPattern(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking grok pattern %s was destroyed: %w", rs.Primary.ID, err)
		}
		if pattern != nil {
			return fmt.Errorf("grok pattern %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccGrokPatternResourceConfig(name, pattern string) string {
	return fmt.Sprintf(`
resource "graylog_grok_pattern" "test" {
  name    = %q
  pattern = %q
}
`, name, pattern)
}
