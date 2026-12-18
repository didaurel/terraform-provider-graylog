package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccPipelineConnectionDataSource proves the data source resolves a
// real connection document by stream_id and surfaces pipeline_ids
// correctly — stream_id is the only real identifier here (see
// pipeline_connection_data_source.go's doc comment).
func TestAccPipelineConnectionDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-pipeline-conn-ds")
	pipelineTitle := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline_conn_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccPipelineConnectionResourceConfig(title, pipelineTitle, true) + `
data "graylog_pipeline_connection" "by_stream_id" {
  stream_id = graylog_pipeline_connection.test.stream_id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_pipeline_connection.by_stream_id", "id", "graylog_pipeline_connection.test", "id"),
					resource.TestCheckResourceAttr("data.graylog_pipeline_connection.by_stream_id", "pipeline_ids.#", "1"),
				),
			},
		},
	})
}
