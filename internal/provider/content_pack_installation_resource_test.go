package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestAccContentPack uploads a content pack with one grok pattern entity
// and two parameters, installs it, and goes through the life cycle:
// missing parameter, import, uninstall_on_destroy updated in place,
// parameters giving the same values updated in place, an invalid value
// refused at plan time, an import block leaving the defaults out, a secret
// in parameters_wo, then a new version of it, a content
// change without a new rev refused, then a new rev, which reinstalls (and
// forgets the imported copy, which doesn't uninstall).
func TestAccContentPack(t *testing.T) {
	suffix := acctest.RandString(8)
	packID := "tf-acc-pack-" + suffix
	patternName := "TF_ACC_" + strings.ToUpper(suffix)
	installation := "graylog_content_pack_installation.test"

	pack := func(rev int, pattern string) string {
		return fmt.Sprintf(`
resource "graylog_content_pack" "test" {
  content = jsonencode({
    v              = "1"
    id             = %[1]q
    rev            = %[2]d
    name           = "tf-acc"
    summary        = "Created by an acceptance test"
    description    = "Created by an acceptance test"
    vendor         = "tf-acc"
    url            = "https://example.com"
    created_at     = "2026-01-01T00:00:00.000Z"
    server_version = "7.0.0"
    parameters = [
      { name = "suffix", title = "Suffix", description = "A string with a default", type = "string", default_value = "x" },
      { name = "count", title = "Count", description = "An integer without a default", type = "integer" },
      { name = "token", title = "Token", description = "A secret with an empty default", type = "string", default_value = "" },
    ]
    entities = [{
      v           = "1"
      id          = "6f1d2c3b-0a4e-4f5d-9c8b-7a6e5d4c3b2a"
      type        = { name = "grok_pattern", version = "1" }
      data        = { name = %[3]q, pattern = %[4]q }
      constraints = [{ type = "server-version", version = ">=7.0.0" }]
    }]
  })
}
`, packID, rev, patternName, pattern)
	}
	install := func(parameters, extra string) string {
		return fmt.Sprintf(`
resource "graylog_content_pack_installation" "test" {
  pack_id    = graylog_content_pack.test.pack_id
  rev        = graylog_content_pack.test.rev
  parameters = %s
  comment    = "tf-acc"
%s}
`, parameters, extra)
	}
	installedToken := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			inst, err := testAccClient().GetContentPackInstallation(context.Background(), packID, s.RootModule().Resources[installation].Primary.ID)
			if err != nil || inst == nil {
				return fmt.Errorf("installation not found (%v)", err)
			}
			if got := inst.Parameters["token"].Value; got != want {
				return fmt.Errorf("installed token = %v, want %q", got, want)
			}
			return nil
		}
	}
	secret := func(token, version string) string {
		return fmt.Sprintf("  parameters_wo         = { token = %q }\n  parameters_wo_version = %q\n", token, version)
	}
	grokPattern := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			p, err := testAccClient().GetGrokPatternByName(context.Background(), patternName)
			if err != nil {
				return err
			}
			if p == nil || p.Pattern != want {
				return fmt.Errorf("grok pattern %s = %+v, want pattern %q", patternName, p, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			ctx := context.Background()
			if p, err := testAccClient().GetGrokPatternByName(ctx, patternName); err != nil || p != nil {
				return fmt.Errorf("grok pattern %s still exists after uninstalling (%v)", patternName, err)
			}
			for _, rev := range []int64{1, 2} {
				if p, err := testAccClient().GetContentPack(ctx, packID, rev); err != nil || p != nil {
					return fmt.Errorf("content pack %s rev %d still exists (%v)", packID, rev, err)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				// count has no default.
				Config:      testAccProviderConfig() + pack(1, "[a-z]+") + install(`{}`, ""),
				ExpectError: regexp.MustCompile(`without a default must\s+be\s+set:\s+count`),
			},
			{
				Config: testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3" }`, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("graylog_content_pack.test", "id", packID+"/1"),
					resource.TestCheckResourceAttr("graylog_content_pack.test", "name", "tf-acc"),
					resource.TestCheckResourceAttrSet(installation, "id"),
					resource.TestCheckResourceAttr(installation, "uninstall_on_destroy", "true"),
					resource.TestCheckResourceAttr(installation, "entities.#", "1"),
					resource.TestCheckResourceAttr(installation, "entities.0.type", "grok_pattern"),
					resource.TestCheckResourceAttr(installation, "entities.0.title", patternName),
					resource.TestCheckResourceAttr(installation, "entities.0.found_on_system", "false"),
					grokPattern("[a-z]+"),
				),
			},
			{
				// The import brings every parameter, the default included.
				ResourceName: installation,
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return packID + "/" + s.RootModule().Resources[installation].Primary.ID, nil
				},
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"parameters"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					a := states[0].Attributes
					if a["parameters.count"] != "3" || a["parameters.suffix"] != "x" {
						return fmt.Errorf("imported parameters = count %q, suffix %q, want 3 and x", a["parameters.count"], a["parameters.suffix"])
					}
					return nil
				},
			},
			{
				Config: testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3" }`, "  uninstall_on_destroy = false\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(installation, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(installation, "uninstall_on_destroy", "false"),
			},
			{
				// Back to true, so that the replacement below uninstalls.
				Config: testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3" }`, ""),
				Check:  resource.TestCheckResourceAttr(installation, "uninstall_on_destroy", "true"),
			},
			{
				// Writing out a default gives the same values: in place.
				Config: testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3", suffix = "x" }`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(installation, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(installation, "parameters.suffix", "x"),
			},
			{
				// Refused at plan time, before anything is uninstalled.
				Config:      testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "three" }`, ""),
				ExpectError: regexp.MustCompile(`"three"\s+is\s+not\s+an\s+integer`),
			},
			{
				// An import block for the same installation, configured
				// without the default: the import holds every parameter,
				// but only updates in place. Both resources leave out suffix.
				Config: testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3" }`, "") + `
import {
  to = graylog_content_pack_installation.imported
  id = "${graylog_content_pack.test.pack_id}/${graylog_content_pack_installation.test.id}"
}

resource "graylog_content_pack_installation" "imported" {
  pack_id              = graylog_content_pack.test.pack_id
  rev                  = graylog_content_pack.test.rev
  parameters           = { count = "3" }
  comment              = "tf-acc"
  uninstall_on_destroy = false
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(installation, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("graylog_content_pack_installation.imported", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("graylog_content_pack_installation.imported", "id", installation, "id"),
					resource.TestCheckNoResourceAttr("graylog_content_pack_installation.imported", "parameters.suffix"),
					grokPattern("[a-z]+"),
				),
			},
			{
				// A secret from parameters_wo, installed at its default
				// until now: reinstalls, and stays out of the state. The
				// imported copy, which the reinstall orphans, is dropped.
				Config: testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3" }`, secret("s3cret", "1")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(installation, plancheck.ResourceActionReplace)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(installation, "parameters.token"),
					resource.TestCheckNoResourceAttr(installation, "parameters_wo.%"),
					resource.TestCheckResourceAttr(installation, "parameters_wo_version", "1"),
					installedToken("s3cret"),
				),
			},
			{
				// A new version installs the new secret.
				Config: testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3" }`, secret("other", "2")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(installation, plancheck.ResourceActionReplace)},
				},
				Check: installedToken("other"),
			},
			{
				Config:      testAccProviderConfig() + pack(1, "[a-z]+") + install(`{ count = "3", token = "x" }`, secret("other", "2")),
				ExpectError: regexp.MustCompile(`Set\s+each\s+parameter\s+in\s+only\s+one\s+of\s+parameters\s+and\s+parameters_wo:\s+token`),
			},
			{
				Config:      testAccProviderConfig() + pack(1, "[0-9]+") + install(`{ count = "3" }`, ""),
				ExpectError: regexp.MustCompile(`Content\s+pack\s+revision\s+can't\s+change`),
			},
			{
				// A new rev: uninstalled, the old revision deleted, the new
				// one uploaded and installed.
				Config: testAccProviderConfig() + pack(2, "[0-9]+") + install(`{ count = "3" }`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("graylog_content_pack.test", plancheck.ResourceActionReplace),
						plancheck.ExpectResourceAction(installation, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("graylog_content_pack.test", "rev", "2"),
					resource.TestCheckResourceAttr(installation, "rev", "2"),
					grokPattern("[0-9]+"),
					func(s *terraform.State) error {
						p, err := testAccClient().GetContentPack(context.Background(), packID, 1)
						if err != nil || p != nil {
							return fmt.Errorf("rev 1 still exists (%v)", err)
						}
						return nil
					},
				),
			},
		},
	})
}
