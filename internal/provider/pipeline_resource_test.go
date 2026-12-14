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

func TestAccPipelineResource(t *testing.T) {
	resourceName := "graylog_pipeline.test"
	title := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccPipelineResourceConfig(title, "Created by an acceptance test"),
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
				Config: testAccProviderConfig() + testAccPipelineResourceConfig(title, "Updated description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
				),
			},
			// Removing description clears it to null server-side (same
			// behavior as graylog_pipeline_rule, confirmed empirically here
			// too) — prove the provider surfaces that correctly.
			{
				Config: testAccProviderConfig() + testAccPipelineResourceConfigNoDescription(title),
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

func testAccPipelineResourceConfig(title, description string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline" "test" {
  title       = %q
  description = %q
  source      = "pipeline \"%s\"\nstage 0 match either\nend"
}
`, title, description, title)
}

func testAccPipelineResourceConfigNoDescription(title string) string {
	return fmt.Sprintf(`
resource "graylog_pipeline" "test" {
  title  = %q
  source = "pipeline \"%s\"\nstage 0 match either\nend"
}
`, title, title)
}
