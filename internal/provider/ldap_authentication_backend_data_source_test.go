package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccLDAPAuthenticationBackendDataSource proves the data source
// resolves a real backend by title (and by id) and surfaces its
// servers/transport_security/user_search_base correctly, without ever
// exposing a bind password.
func TestAccLDAPAuthenticationBackendDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-ldap-backend-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourceConfig(title, "ou=users,dc=example,dc=com") + `
data "graylog_ldap_authentication_backend" "by_title" {
  title = graylog_ldap_authentication_backend.test.title
}

data "graylog_ldap_authentication_backend" "by_id" {
  id = graylog_ldap_authentication_backend.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_ldap_authentication_backend.by_title", "id", "graylog_ldap_authentication_backend.test", "id"),
					resource.TestCheckResourceAttrPair("data.graylog_ldap_authentication_backend.by_id", "title", "graylog_ldap_authentication_backend.test", "title"),
					resource.TestCheckResourceAttr("data.graylog_ldap_authentication_backend.by_title", "transport_security", "none"),
					resource.TestCheckResourceAttr("data.graylog_ldap_authentication_backend.by_title", "user_search_base", "ou=users,dc=example,dc=com"),
					resource.TestCheckResourceAttr("data.graylog_ldap_authentication_backend.by_title", "servers.#", "1"),
					resource.TestCheckResourceAttr("data.graylog_ldap_authentication_backend.by_title", "system_user_password_set", "false"),
				),
			},
		},
	})
}
