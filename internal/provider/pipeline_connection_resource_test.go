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

func TestAccPipelineConnectionResource(t *testing.T) {
	resourceName := "graylog_pipeline_connection.test"
	title := acctest.RandomWithPrefix("tf-acc-pipeline-conn")
	pipelineTitle := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline_conn"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineConnectionDestroy,
		Steps: []resource.TestStep{
			// Create + Read: connect one pipeline
			{
				Config: testAccProviderConfig() + testAccPipelineConnectionResourceConfig(title, pipelineTitle, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "stream_id"),
					resource.TestCheckResourceAttr(resourceName, "pipeline_ids.#", "1"),
				),
			},
			// ImportState — imported by stream_id, not "id" (see schema doc)
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccPipelineConnectionImportStateID(resourceName),
			},
			// Update: disconnect it (empty pipeline_ids) — proves Update
			// handles going back down to zero, not just non-empty sets.
			{
				Config: testAccProviderConfig() + testAccPipelineConnectionResourceConfig(title, pipelineTitle, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "pipeline_ids.#", "0"),
				),
			},
		},
	})
}

// testAccPipelineConnectionImportStateID returns the stream_id attribute as
// the import ID — this resource is keyed by stream_id, not "id" (there's no
// lookup endpoint for the connection document's own id).
func testAccPipelineConnectionImportStateID(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		return rs.Primary.Attributes["stream_id"], nil
	}
}

// testAccCheckPipelineConnectionDestroy verifies every
// graylog_pipeline_connection in the test's final state actually has an
// empty pipeline_ids in Graylog — the connection document itself is never
// deletable (see client.SetPipelineConnection's doc comment), so "destroyed"
// means disconnected, not absent.
func testAccCheckPipelineConnectionDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_pipeline_connection" {
			continue
		}
		connection, err := testAccClient().GetPipelineConnection(context.Background(), rs.Primary.Attributes["stream_id"])
		if err != nil {
			return fmt.Errorf("error checking pipeline connection for stream %s was destroyed: %w", rs.Primary.Attributes["stream_id"], err)
		}
		if connection != nil && len(connection.PipelineIDs) > 0 {
			return fmt.Errorf("stream %s still has pipelines connected in Graylog: %v", rs.Primary.Attributes["stream_id"], connection.PipelineIDs)
		}
	}
	return nil
}

func testAccPipelineConnectionResourceConfig(title, pipelineTitle string, connected bool) string {
	pipelineIDs := "[]"
	if connected {
		pipelineIDs = "[graylog_pipeline.test.id]"
	}
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = "%[1]s-index-set"
  description = "Index set used by the pipeline connection acceptance test"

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
  title = %[1]q

  index_set_id                       = graylog_index_set.test.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}

resource "graylog_pipeline" "test" {
  title  = %[2]q
  source = "pipeline \"%[2]s\"\nstage 0 match either\nend"
}

resource "graylog_pipeline_connection" "test" {
  stream_id    = graylog_stream.test.id
  pipeline_ids = %[3]s
}
`, title, pipelineTitle, pipelineIDs)
}
