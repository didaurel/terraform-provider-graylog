package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccGrokPatternDataSource covers both lookup paths (name and id).
func TestAccGrokPatternDataSource(t *testing.T) {
	// No hyphen, same precaution as the grok pattern resource's own test.
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_grok_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGrokPatternDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccGrokPatternResourceConfig(name, `\d+`) + `
data "graylog_grok_pattern" "by_name" {
  name = graylog_grok_pattern.test.name
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_grok_pattern.by_name", "id", "graylog_grok_pattern.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccGrokPatternResourceConfig(name, `\d+`) + `
data "graylog_grok_pattern" "by_id" {
  id = graylog_grok_pattern.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_grok_pattern.by_id", "name", "graylog_grok_pattern.test", "name"),
					resource.TestCheckResourceAttrPair("data.graylog_grok_pattern.by_id", "pattern", "graylog_grok_pattern.test", "pattern"),
				),
			},
		},
	})
}

// TestAccGrokPatternDataSourceNotFound proves the "not found" error path a
// user actually hits (a typo'd name/id) surfaces a clear error instead of
// an empty/zero-value result — audit n°32 flagged that no data source had
// any negative-path test coverage at all.
func TestAccGrokPatternDataSourceNotFound(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
data "graylog_grok_pattern" "missing" {
  name = "tf-acc-grok-pattern-that-does-not-exist"
}
`,
				ExpectError: regexp.MustCompile(`(?i)not found`),
			},
		},
	})
}

// TestAccGrokPatternDataSourceAmbiguousName proves that two grok patterns
// sharing a name (Graylog doesn't enforce uniqueness) errors instead of
// silently picking one — the other negative path audit n°32 flagged.
func TestAccGrokPatternDataSourceAmbiguousName(t *testing.T) {
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_grok_ds_dup"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGrokPatternDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_grok_pattern" "dup1" {
  name    = %[1]q
  pattern = "\\d+"
}

resource "graylog_grok_pattern" "dup2" {
  name    = %[1]q
  pattern = "\\w+"
}

data "graylog_grok_pattern" "ambiguous" {
  name       = %[1]q
  depends_on = [graylog_grok_pattern.dup1, graylog_grok_pattern.dup2]
}
`, name),
				ExpectError: regexp.MustCompile(`match name`),
			},
		},
	})
}

// TestAccGrokPatternDataSourceExactlyOneOf proves the ConfigValidators
// check (shared machinery across every title/name-keyed data source) does
// fire at plan time when neither name nor id is set — the third negative
// path audit n°32 flagged.
func TestAccGrokPatternDataSourceExactlyOneOf(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
data "graylog_grok_pattern" "neither" {
}
`,
				ExpectError: regexp.MustCompile(`(?i)invalid attribute combination`),
			},
		},
	})
}
