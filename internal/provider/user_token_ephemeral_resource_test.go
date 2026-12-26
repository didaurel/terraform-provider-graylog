package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// TestAccUserTokenEphemeralResource checks the token works during the run
// (a second graylog provider authenticates with it, and its Configure
// rejects invalid credentials), that no Graylog object in state holds it,
// and that every token the run opened is revoked once it's over. The echo
// provider copies the ephemeral result into its own state, which is the
// only way for a test to read it.
func TestAccUserTokenEphemeralResource(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-ephemeral-token")
	var adminID, tokenValue string

	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_11_0),
			skipOpenTofuBelow1_12{},
		},
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"graylog": testAccProtoV6ProviderFactories["graylog"],
			"echo":    echoprovider.NewProviderServer(),
		},
		CheckDestroy: func(*terraform.State) error { return testAccCheckNoTokenNamed(adminID, name) },
		Steps: []resource.TestStep{
			{
				Config:      testAccProviderConfig() + testAccUserTokenEphemeralConfig(name, `token_ttl = "1h"`, "token"),
				ExpectError: regexp.MustCompile(`must be an ISO-8601 duration`),
				PlanOnly:    true,
			},
			{
				Config: testAccProviderConfig() + testAccUserTokenEphemeralConfig(name, "", "token"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("echo.token", "data.id"),
					resource.TestCheckResourceAttrSet("echo.token", "data.token"),
					resource.TestCheckResourceAttrSet("echo.token", "data.expires_at"),
					resource.TestCheckResourceAttr("echo.token", "data.token_ttl", "PT1H"),
					resource.TestCheckResourceAttr("echo.token", "data.name", name),
					// Authenticated with the ephemeral token.
					resource.TestCheckResourceAttr("data.graylog_user.via_token", "username", "admin"),
					func(s *terraform.State) error {
						adminID = s.RootModule().Resources["data.graylog_user.admin"].Primary.Attributes["id"]
						tokenValue = s.RootModule().Resources["echo.token"].Primary.Attributes["data.token"]
						return nil
					},
					func(s *terraform.State) error { return testAccCheckStateLacks(s, tokenValue) },
					func(*terraform.State) error { return testAccCheckNoTokenNamed(adminID, name) },
				),
			},
			{
				// A new echo resource: echo never updates one that already
				// exists, so echo.token would still show the first run's result.
				Config: testAccProviderConfig() + testAccUserTokenEphemeralConfig(name, `token_ttl = "PT15M"`, "token_15m"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("echo.token_15m", "data.token_ttl", "PT15M"),
					func(*terraform.State) error { return testAccCheckNoTokenNamed(adminID, name) },
				),
			},
		},
	})
}

// skipOpenTofuBelow1_12 skips the test on OpenTofu 1.11: it stores
// ephemeral resources in the plan, so the plan the framework checks after
// each apply is never empty, although the readable plan says "No changes".
// OpenTofu 1.12 no longer does (opentofu/opentofu#3897). The test's checks
// themselves (the token works, is revoked, stays out of state) pass on
// 1.11.14: they run before that plan. Terraform 1.11 is not affected.
type skipOpenTofuBelow1_12 struct{}

func (skipOpenTofuBelow1_12) CheckTerraformVersion(_ context.Context, req tfversion.CheckTerraformVersionRequest, resp *tfversion.CheckTerraformVersionResponse) {
	if os.Getenv("TF_ACC_PROVIDER_HOST") == "registry.opentofu.org" && req.TerraformVersion.LessThan(version.Must(version.NewVersion("1.12.0"))) {
		resp.Skip = "OpenTofu 1.11 stores ephemeral resources in the plan, so the post-apply plan is never empty (fixed in 1.12)"
	}
}

// testAccCheckNoTokenNamed fails if userID still has a token called name:
// every token the ephemeral resource opened must be revoked by Close.
func testAccCheckNoTokenNamed(userID, name string) error {
	if userID == "" {
		return nil // the run failed before reading the admin user
	}
	tokens, err := testAccClient().ListTokens(context.Background(), userID)
	if err != nil {
		return err
	}
	for _, tok := range tokens {
		if tok.Name == name {
			return fmt.Errorf("token %s (%s) still exists after the run: Close didn't revoke it", tok.ID, tok.Name)
		}
	}
	return nil
}

// testAccCheckStateLacks fails if any graylog_* object in state holds
// value. The echo resource is skipped: copying the ephemeral value into
// state is its whole purpose.
func testAccCheckStateLacks(s *terraform.State, value string) error {
	if value == "" {
		return fmt.Errorf("no token value to look for")
	}
	for addr, rs := range s.RootModule().Resources {
		if strings.HasPrefix(addr, "echo.") {
			continue
		}
		for k, v := range rs.Primary.Attributes {
			if strings.Contains(v, value) {
				return fmt.Errorf("%s.%s holds the ephemeral token", addr, k)
			}
		}
	}
	return nil
}

func testAccUserTokenEphemeralConfig(name, extra, echoName string) string {
	return fmt.Sprintf(`
data "graylog_user" "admin" {
  username = "admin"
}

ephemeral "graylog_user_token" "test" {
  user_id = data.graylog_user.admin.id
  name    = %[1]q
  %[2]s
}

# A second provider authenticated with the ephemeral token: its Configure
# checks the credentials, so reading through it proves the token works.
provider "graylog" {
  alias = "ephemeral"
  token = ephemeral.graylog_user_token.test.token
}

data "graylog_user" "via_token" {
  provider = graylog.ephemeral
  username = "admin"
}

provider "echo" {
  data = ephemeral.graylog_user_token.test
}

resource "echo" %[3]q {}
`, name, extra, echoName)
}

func TestSkipOpenTofuBelow1_12(t *testing.T) {
	tests := []struct {
		host, version string
		skip          bool
	}{
		{"registry.opentofu.org", "1.11.14", true},
		{"registry.opentofu.org", "1.12.0", false},
		{"registry.opentofu.org", "1.13.13", false},
		{"", "1.11.0", false}, // Terraform
		{"", "1.17.3", false}, // Terraform
	}
	for _, tt := range tests {
		t.Run(tt.host+" "+tt.version, func(t *testing.T) {
			t.Setenv("TF_ACC_PROVIDER_HOST", tt.host)
			var resp tfversion.CheckTerraformVersionResponse
			skipOpenTofuBelow1_12{}.CheckTerraformVersion(context.Background(),
				tfversion.CheckTerraformVersionRequest{TerraformVersion: version.Must(version.NewVersion(tt.version))}, &resp)
			if got := resp.Skip != ""; got != tt.skip {
				t.Errorf("skip = %v (%q), want %v", got, resp.Skip, tt.skip)
			}
		})
	}
}
