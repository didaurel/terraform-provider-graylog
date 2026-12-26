package provider

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccLDAPDefaultRolesConfig is a backend whose default_roles is the
// given HCL expression, next to a graylog_role named roleName.
func testAccLDAPDefaultRolesConfig(title, roleName, defaultRoles string) string {
	return fmt.Sprintf(`
resource "graylog_role" "test" {
  name        = %[2]q
  permissions = ["streams:read"]
}

resource "graylog_ldap_authentication_backend" "roles" {
  title         = %[1]q
  default_roles = %[3]s

  servers = [{ host = "ldap.example.com", port = 389 }]

  transport_security       = "none"
  user_search_base         = "dc=example,dc=com"
  user_search_pattern      = "(uid={0})"
  user_name_attribute      = "uid"
  user_full_name_attribute = "cn"
}
`, title, roleName, defaultRoles)
}

// testAccCheckBackendStoredRoles checks the role IDs Graylog stores for the
// backend are exactly those of roleNames, looked up through the API.
func testAccCheckBackendStoredRoles(resourceName string, roleNames ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		ctx := context.Background()
		backend, err := testAccClient().GetAuthenticationBackend(ctx, rs.Primary.ID)
		if err != nil || backend == nil {
			return fmt.Errorf("could not read backend %s: %v", rs.Primary.ID, err)
		}
		var want []string
		for _, name := range roleNames {
			id, err := testAccClient().GetRoleID(ctx, name)
			if err != nil || id == "" {
				return fmt.Errorf("could not look up role %q: %v", name, err)
			}
			want = append(want, id)
		}
		got := append([]string(nil), backend.DefaultRoles...)
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			return fmt.Errorf("Graylog stores default_roles %v, want the IDs of %v (%v)", got, roleNames, want)
		}
		return nil
	}
}

// TestAccLDAPAuthenticationBackendDefaultRoles: names and IDs (including
// the ID of a role created in the same apply, unknown at plan time) are
// sent as IDs, and state keeps the form the configuration used.
func TestAccLDAPAuthenticationBackendDefaultRoles(t *testing.T) {
	name := "graylog_ldap_authentication_backend.roles"
	title := acctest.RandomWithPrefix("tf-acc-ldap-roles")
	roleName := acctest.RandomWithPrefix("tf-acc-ldap-role")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccLDAPDefaultRolesConfig(title, roleName, `["Reader", graylog_role.test.id]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("graylog_role.test", "id"),
					resource.TestCheckTypeSetElemAttr(name, "default_roles.*", "Reader"),
					resource.TestCheckTypeSetElemAttrPair(name, "default_roles.*", "graylog_role.test", "id"),
					resource.TestCheckResourceAttr(name, "default_role_ids.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(name, "default_role_ids.*", "graylog_role.test", "id"),
					testAccCheckBackendStoredRoles(name, "Reader", roleName),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			// Import has no reference: default_roles comes back as names.
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"default_roles", "system_user_password_wo", "system_user_password_wo_version"},
			},
			// Names only.
			{
				Config: testAccProviderConfig() + testAccLDAPDefaultRolesConfig(title, roleName, fmt.Sprintf(`["Reader", %q]`, roleName)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(name, "default_roles.*", roleName),
					testAccCheckBackendStoredRoles(name, "Reader", roleName),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccLDAPAuthenticationBackendDefaultRolesUnknown: an unknown role
// fails the plan instead of being stored and silently ignored.
func TestAccLDAPAuthenticationBackendDefaultRolesUnknown(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-ldap-roles-unknown")
	roleName := acctest.RandomWithPrefix("tf-acc-ldap-role")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccProviderConfig() + testAccLDAPDefaultRolesConfig(title, roleName, `["Reader", "No Such Role"]`),
				ExpectError: regexp.MustCompile(`no role with this name or ID: "No Such Role"`),
			},
		},
	})
}

// TestAccLDAPAuthenticationBackendDefaultRolesStoredName: a role NAME
// stored in Graylog (what 0.1.8's documentation led to, and Graylog
// ignores) shows up as a planned update, and applying stores the ID.
func TestAccLDAPAuthenticationBackendDefaultRolesStoredName(t *testing.T) {
	name := "graylog_ldap_authentication_backend.roles"
	title := acctest.RandomWithPrefix("tf-acc-ldap-roles-fix")
	roleName := acctest.RandomWithPrefix("tf-acc-ldap-role")
	cfg := testAccProviderConfig() + testAccLDAPDefaultRolesConfig(title, roleName, `["Reader"]`)
	var backendID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: func(s *terraform.State) error {
					backendID = s.RootModule().Resources[name].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() {
					ctx := context.Background()
					backend, err := testAccClient().GetAuthenticationBackend(ctx, backendID)
					if err != nil || backend == nil {
						t.Fatalf("could not read backend %s: %v", backendID, err)
					}
					backend.DefaultRoles = []string{"Reader"} // the name, as 0.1.8 sent it
					backend.Config.SystemUserPassword = ""    // a read is_set object can't be written back
					if _, err := testAccClient().UpdateAuthenticationBackend(ctx, backendID, backend); err != nil {
						t.Fatalf("could not store a role name on backend %s: %v", backendID, err)
					}
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(name, "default_roles.*", "Reader"),
					testAccCheckBackendStoredRoles(name, "Reader"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}
