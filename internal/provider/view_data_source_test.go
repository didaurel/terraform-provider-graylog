package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccViewDataSources reads a dashboard and a saved search by id and by
// title, and checks that a dashboard's id doesn't read as a saved search.
func TestAccViewDataSources(t *testing.T) {
	for _, kind := range []viewKind{dashboardKind, savedSearchKind} {
		t.Run(kind.typeName, func(t *testing.T) {
			resourceType := "graylog_" + kind.typeName
			title := "tf-acc-ds-" + kind.typeName + "-" + acctest.RandString(8)
			lookups := fmt.Sprintf(`
data %[1]q "by_id" {
  id = %[1]s.test.id
}

data %[1]q "by_title" {
  title = %[1]s.test.title
}
`, resourceType)
			// search and state hold Graylog's whole JSON, defaults included,
			// while the resource's state only keeps what its configuration
			// sets: check they contain the configured IDs instead.
			check := func(dataSource string) resource.TestCheckFunc {
				checks := []resource.TestCheckFunc{
					resource.TestMatchResourceAttr(dataSource, "search", regexp.MustCompile(`"6c5a8e3e-4f8a-4b8e-9d55-0a1d4c1e7a01"`)),
					resource.TestMatchResourceAttr(dataSource, "state", regexp.MustCompile(`"0b1f6c2d-8e4a-4c0b-b7f3-5d2a9e6c4b02"`)),
				}
				for _, attr := range []string{"id", "title", "summary", "description", "search_id"} {
					checks = append(checks, resource.TestCheckResourceAttrPair(dataSource, attr, resourceType+".test", attr))
				}
				return resource.ComposeAggregateTestCheckFunc(checks...)
			}
			other := kind.other()
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				CheckDestroy:             testAccCheckDashboardDestroy,
				Steps: []resource.TestStep{
					{
						Config: testAccViewConfig(resourceType, title, 300, 6) + lookups,
						Check: resource.ComposeAggregateTestCheckFunc(
							check("data."+resourceType+".by_id"),
							check("data."+resourceType+".by_title"),
						),
					},
					{
						Config: testAccViewConfig(resourceType, title, 300, 6) + fmt.Sprintf(`
data %q "wrong_type" {
  id = %s.test.id
}
`, "graylog_"+other.typeName, resourceType),
						ExpectError: regexp.MustCompile("Not a " + other.noun),
					},
					{
						Config: testAccViewConfig(resourceType, title, 300, 6) + fmt.Sprintf(`
data %q "missing" {
  title = "tf-acc-no-such-view-%s"
}
`, resourceType, acctest.RandString(8)),
						ExpectError: regexp.MustCompile("No " + kind.noun + " with title"),
					},
				},
			})
		})
	}
}
