package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccPipelineResource(t *testing.T) {
	resourceName := "graylog_pipeline.test"
	// This is the pipeline's name as embedded in `source`
	// (pipeline "<name>" ...), NOT a separate "title" attribute — see
	// testAccPipelineResourceConfig.
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline"), "-", "_")
	renamedName := name + "_renamed"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineDestroy,
		Steps: []resource.TestStep{
			// Create + Read. "title" is Computed, derived by Graylog from
			// the `pipeline "<name>"` line inside source (confirmed
			// empirically, same as graylog_pipeline_rule's title).
			{
				Config: testAccProviderConfig() + testAccPipelineResourceConfig(name, "Created by an acceptance test"),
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
				Config: testAccProviderConfig() + testAccPipelineResourceConfig(name, "Updated description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
				),
			},
			// Changing the pipeline's name INSIDE source updates the
			// derived "title" too on a plain Update — regression test for
			// the bug fixed here (title used to be independently settable
			// and Required, so diverging from source's own name crashed
			// Create with "Provider produced inconsistent result").
			{
				Config: testAccProviderConfig() + testAccPipelineResourceConfig(renamedName, "Updated description"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue(resourceName, tfjsonpath.New("title"), knownvalue.StringExact(renamedName)),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", renamedName),
				),
			},
			// Removing description clears it to null server-side (same
			// behavior as graylog_pipeline_rule, confirmed empirically here
			// too) — prove the provider surfaces that correctly.
			{
				Config: testAccProviderConfig() + testAccPipelineResourceConfigNoDescription(renamedName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "description"),
				),
			},
		},
	})
}

// testAccCheckPipelineDestroy verifies every graylog_pipeline in the test's
// final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckPipelineDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_pipeline" {
			continue
		}
		pipeline, err := testAccClient().GetPipeline(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking pipeline %s was destroyed: %w", rs.Primary.ID, err)
		}
		if pipeline != nil {
			return fmt.Errorf("pipeline %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

// testAccPipelineResourceConfig takes "name" (the pipeline's name as it
// appears inside source's `pipeline "<name>"` line) — there is no separate
// "title" argument to set, "title" is Computed (see schema doc comment).
func testAccPipelineResourceConfig(name, description string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline" "test" {
  description = %q
  source      = "pipeline \"%s\"\nstage 0 match either\nend"
}
`, description, name)
}

func testAccPipelineResourceConfigNoDescription(name string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline" "test" {
  source = "pipeline \"%s\"\nstage 0 match either\nend"
}
`, name)
}
