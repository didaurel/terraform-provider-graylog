package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccPipelineRuleResource(t *testing.T) {
	resourceName := "graylog_pipeline_rule.test"
	// This is the rule's name as embedded in `source` (rule "<name>" ...),
	// NOT a separate "title" attribute — see testAccPipelineRuleResourceConfig.
	// Graylog titles are stored as identifiers in GRL source too, same
	// "no hyphen" reasoning as graylog_grok_pattern's name, kept consistent
	// here even though titles aren't validated the same way, to avoid an
	// unrelated acctest flake.
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline_rule"), "-", "_")
	renamedName := name + "_renamed"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineRuleDestroy,
		Steps: []resource.TestStep{
			// Create + Read. "title" is Computed, derived by Graylog from
			// the `rule "<name>"` line inside source (confirmed
			// empirically: a request's own "title" field is silently
			// overwritten) — asserting it here proves that derivation,
			// not an independently-stored value.
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfig(name, "Created by an acceptance test"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", name),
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
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfig(name, "Updated description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
				),
			},
			// Changing the rule's name INSIDE source (not a separate
			// "title" attribute — there isn't one to set) updates the
			// derived "title" too on a plain Update, no replace needed.
			// This is the regression test for the actual bug fixed here:
			// title used to be a Required, independently-set attribute,
			// so the moment it diverged from source's own `rule "NAME"`
			// (which every prior test happened to avoid, by always using
			// the same string for both), Create failed with "Provider
			// produced inconsistent result after apply".
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfig(renamedName, "Updated description"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue(resourceName, tfjsonpath.New("title"), knownvalue.StringExact(renamedName)),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", renamedName),
				),
			},
			// Removing description entirely clears it to null server-side
			// (confirmed empirically) — prove the provider surfaces that
			// correctly instead of carrying the old value forward.
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfigNoDescription(renamedName),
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

// testAccPipelineRuleResourceConfig takes "name" (the rule's name as it
// appears inside source's `rule "<name>"` line) — there is no separate
// "title" argument to set, "title" is Computed (see schema doc comment).
func testAccPipelineRuleResourceConfig(name, description string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline_rule" "test" {
  description = %q
  source      = "rule \"%s\"\nwhen\n  true\nthen\nend"
}
`, description, name)
}

func testAccPipelineRuleResourceConfigNoDescription(name string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline_rule" "test" {
  source = "rule \"%s\"\nwhen\n  true\nthen\nend"
}
`, name)
}

func TestStringPtrOrNil(t *testing.T) {
	if got := stringPtrOrNil(types.StringNull()); got != nil {
		t.Errorf("null: got %q, want nil", *got)
	}
	if got := stringPtrOrNil(types.StringUnknown()); got != nil {
		t.Errorf("unknown: got %q, want nil", *got)
	}
	// An explicit "" is a value, not an absence: it is sent as is.
	for _, v := range []string{"", "Drops debug messages"} {
		got := stringPtrOrNil(types.StringValue(v))
		if got == nil || *got != v {
			t.Errorf("value %q: got %v, want a pointer to it", v, got)
		}
	}
}
