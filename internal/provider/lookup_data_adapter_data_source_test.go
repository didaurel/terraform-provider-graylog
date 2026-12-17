package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccLookupDataAdapterDataSource covers both lookup paths (title and
// id), same reasoning as graylog_stream's data source: data adapter
// titles aren't enforced unique by Graylog either.
func TestAccLookupDataAdapterDataSource(t *testing.T) {
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_adapter_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupDataAdapterDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceConfig(name, "/tmp/tf-acc-adapter-ds.csv") + `
data "graylog_lookup_data_adapter" "by_title" {
  title = graylog_lookup_data_adapter.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_lookup_data_adapter.by_title", "id", "graylog_lookup_data_adapter.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceConfig(name, "/tmp/tf-acc-adapter-ds.csv") + `
data "graylog_lookup_data_adapter" "by_id" {
  id = graylog_lookup_data_adapter.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_lookup_data_adapter.by_id", "title", "graylog_lookup_data_adapter.test", "title"),
					resource.TestCheckResourceAttrPair("data.graylog_lookup_data_adapter.by_id", "name", "graylog_lookup_data_adapter.test", "name"),
				),
			},
		},
	})
}
