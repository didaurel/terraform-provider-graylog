package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccStreamDataSource covers both lookup paths added to resolve the
// "title alone is ambiguous" finding: by title (the original behavior)
// and by id (the new, unambiguous alternative — see ConfigValidators on
// streamDataSource).
func TestAccStreamDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-stream-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Created for the stream data source acceptance test", false) + `
data "graylog_stream" "by_title" {
  title = graylog_stream.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_stream.by_title", "id", "graylog_stream.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Created for the stream data source acceptance test", false) + `
data "graylog_stream" "by_id" {
  id = graylog_stream.test.id
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_stream.by_id", "title", "graylog_stream.test", "title"),
			},
		},
	})
}

// TestAccStreamDataSourceAmbiguousTitle proves that two streams sharing a
// title (Graylog does not enforce stream title uniqueness, unlike grok
// pattern names — see grok_patterns.go's GetGrokPatternByName doc comment
// for the empirical finding that moved this test off graylog_grok_pattern,
// where it's actually impossible) errors instead of silently picking one.
// One of the negative paths audit n°32 flagged.
func TestAccStreamDataSourceAmbiguousTitle(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-stream-ds-dup")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_index_set" "dup1" {
  title       = "%[1]s-index-set-1"
  description = "Index set used by the stream data source ambiguous-title test"

  index_prefix   = "%[1]s-index-1"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20

  delete_indices_on_destroy = true
}

resource "graylog_stream" "dup1" {
  title       = %[1]q
  description = "Created for the stream data source ambiguous-title test"

  index_set_id                       = graylog_index_set.dup1.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}

resource "graylog_index_set" "dup2" {
  title       = "%[1]s-index-set-2"
  description = "Index set used by the stream data source ambiguous-title test"

  index_prefix   = "%[1]s-index-2"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20

  delete_indices_on_destroy = true
}

resource "graylog_stream" "dup2" {
  title       = %[1]q
  description = "Created for the stream data source ambiguous-title test"

  index_set_id                       = graylog_index_set.dup2.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}

data "graylog_stream" "ambiguous" {
  title      = %[1]q
  depends_on = [graylog_stream.dup1, graylog_stream.dup2]
}
`, title),
				ExpectError: regexp.MustCompile(`match title`),
			},
		},
	})
}
