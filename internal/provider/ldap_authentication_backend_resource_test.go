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
			// ImportState — system_user_password can't round-trip (see
			// the resource's doc comment), so it's excluded from the
			// verification diff.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"system_user_password"},
			},
			// Update (user_search_base + transport_security)
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourceConfig(title, "dc=example,dc=com,dc=updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "user_search_base", "dc=example,dc=com,dc=updated"),
				),
			},
		},
	})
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
