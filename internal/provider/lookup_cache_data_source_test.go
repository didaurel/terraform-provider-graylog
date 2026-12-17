package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccLookupCacheDataSource covers both lookup paths (title and id),
// same reasoning as graylog_stream's data source: cache titles aren't
// enforced unique by Graylog either.
func TestAccLookupCacheDataSource(t *testing.T) {
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_cache_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupCacheDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccLookupCacheResourceConfig(name, 1000) + `
data "graylog_lookup_cache" "by_title" {
  title = graylog_lookup_cache.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_lookup_cache.by_title", "id", "graylog_lookup_cache.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccLookupCacheResourceConfig(name, 1000) + `
data "graylog_lookup_cache" "by_id" {
  id = graylog_lookup_cache.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_lookup_cache.by_id", "title", "graylog_lookup_cache.test", "title"),
					resource.TestCheckResourceAttrPair("data.graylog_lookup_cache.by_id", "name", "graylog_lookup_cache.test", "name"),
				),
			},
		},
	})
}
