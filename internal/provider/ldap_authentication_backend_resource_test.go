package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccLDAPAuthenticationBackendResource(t *testing.T) {
	resourceName := "graylog_ldap_authentication_backend.test"
	title := acctest.RandomWithPrefix("tf-acc-ldap-backend")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourceConfig(title, "dc=example,dc=com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "user_search_base", "dc=example,dc=com"),
					resource.TestCheckResourceAttr(resourceName, "transport_security", "none"),
					resource.TestCheckResourceAttr(resourceName, "user_unique_id_attribute", "entryUUID"),
					resource.TestCheckResourceAttr(resourceName, "email_attributes.#", "2"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			// ImportState — system_user_password_wo is WriteOnly, it can't
			// round-trip, so it's excluded from the verification diff.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"system_user_password_wo", "system_user_password_wo_version"},
			},
			// Update (user_search_base + transport_security)
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourceConfig(title, "dc=example,dc=com,dc=updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "user_search_base", "dc=example,dc=com,dc=updated"),
					resource.TestCheckResourceAttr(resourceName, "system_user_password_set", "false"),
				),
			},
		},
	})
}

// TestAccLDAPAuthenticationBackendResourcePassword proves
// system_user_password_wo round-trips functionally (system_user_password_set
// flips to true once set), and that omitting it on a later Update clears
// it — confirmed empirically against a real Graylog instance before this
// resource was written this way (see the package doc comment), and
// exercised again here end-to-end.
func TestAccLDAPAuthenticationBackendResourcePassword(t *testing.T) {
	resourceName := "graylog_ldap_authentication_backend.pwd_test"
	title := acctest.RandomWithPrefix("tf-acc-ldap-backend-pwd")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: []resource.TestStep{
			// Create with a password set.
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourcePasswordConfig(title, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "system_user_password_set", "true"),
				),
			},
			// Update that changes an unrelated attribute (title) while
			// RESENDING system_user_password_wo keeps the password set —
			// this is the actual justification for resending it
			// unconditionally rather than gating on the version: the
			// common case is "something else about this resource
			// changed", not "the password changed" (audit n°29's
			// finding — this step was missing).
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourcePasswordConfig(title+"_kept", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "system_user_password_set", "true"),
				),
			},
			// Update that omits system_user_password_wo (title change
			// forces an Update) clears it — proving the "resend every
			// time" design, not "preserve on omit".
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourcePasswordConfig(title+"_renamed", false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "system_user_password_set", "false"),
				),
			},
		},
	})
}

func testAccLDAPAuthenticationBackendResourcePasswordConfig(title string, withPassword bool) string {
	passwordBlock := ""
	if withPassword {
		passwordBlock = `
  system_user_password_wo         = "s3cr3t"
  system_user_password_wo_version = "1"
`
	}
	return fmt.Sprintf(`
resource "graylog_ldap_authentication_backend" "pwd_test" {
  title = %q

  servers = [
    {
      host = "ldap.example.com"
      port = 389
    }
  ]

  transport_security       = "none"
  user_search_base         = "dc=example,dc=com"
  user_search_pattern      = "(uid={0})"
  user_name_attribute      = "uid"
  user_full_name_attribute = "cn"
%s}
`, title, passwordBlock)
}

func testAccCheckLDAPAuthenticationBackendDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_ldap_authentication_backend" {
			continue
		}
		backend, err := testAccClient().GetAuthenticationBackend(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking LDAP authentication backend %s was destroyed: %w", rs.Primary.ID, err)
		}
		if backend != nil {
			return fmt.Errorf("LDAP authentication backend %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccLDAPAuthenticationBackendResourceConfig(title, userSearchBase string) string {
	return fmt.Sprintf(`
resource "graylog_ldap_authentication_backend" "test" {
  title = %q

  servers = [
    {
      host = "ldap.example.com"
      port = 389
    }
  ]

  transport_security       = "none"
  user_search_base         = %q
  user_search_pattern      = "(uid={0})"
  user_name_attribute      = "uid"
  user_full_name_attribute = "cn"
}
`, title, userSearchBase)
}
