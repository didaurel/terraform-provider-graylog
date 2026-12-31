package provider

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// TestAccTimeouts creates an index set and an input with a timeouts
// block, checks an invalid duration is refused at plan time, then changes
// the input (its update timeout applies) and the timeouts themselves.
func TestAccTimeouts(t *testing.T) {
	suffix := acctest.RandString(8)
	port := 20000 + rand.Intn(10000)
	config := func(inputTitle, timeout string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title                     = "tf-acc-timeouts-%[1]s"
  index_prefix              = "tf-acc-timeouts-%[1]s"
  shards                    = 1
  replicas                  = 0
  index_analyzer            = "standard"
  rotation_min_lifetime     = "P30D"
  rotation_max_lifetime     = "P40D"
  max_number_of_indices     = 5
  delete_indices_on_destroy = true

  timeouts {
    create = %[4]q
  }
}

resource "graylog_input" "test" {
  title = %[2]q
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  configuration = jsonencode({
    bind_address = "0.0.0.0"
    port         = %[3]d
  })

  timeouts {
    create = %[4]q
    update = %[4]q
  }
}
`, strings.ToLower(suffix), inputTitle, port, timeout)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("tf-acc-timeouts-"+suffix, "3m"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("graylog_index_set.test", "timeouts.create", "3m"),
					resource.TestCheckResourceAttr("graylog_input.test", "timeouts.update", "3m"),
					resource.TestCheckResourceAttr("graylog_input.test", "state", "RUNNING"),
				),
			},
			{
				// Not the last step: the post-test destroy uses the last
				// step's configuration, which must be valid.
				Config:      config("tf-acc-timeouts-"+suffix, "soon"),
				ExpectError: regexp.MustCompile(`Invalid\s+Attribute\s+Value\s+Time\s+Duration`),
			},
			{
				Config: config("tf-acc-timeouts-renamed-"+suffix, "4m"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("graylog_input.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("graylog_index_set.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("graylog_input.test", "title", "tf-acc-timeouts-renamed-"+suffix),
					resource.TestCheckResourceAttr("graylog_input.test", "timeouts.update", "4m"),
					resource.TestCheckResourceAttr("graylog_input.test", "state", "RUNNING"),
				),
			},
		},
	})
}
