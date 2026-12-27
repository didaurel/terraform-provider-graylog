package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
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
			// changed", not "the password changed".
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

// TestAccLDAPAuthenticationBackendResourceExternalPasswordClear proves
// ModifyPlan's proactive correction actually detects a password cleared
// OUTSIDE Terraform (e.g. the Graylog UI): nothing in the Terraform
// config changes, but the plan must still be non-empty. This is why the
// no-op check compares the corrected plan, not the original incoming one.
func TestAccLDAPAuthenticationBackendResourceExternalPasswordClear(t *testing.T) {
	// testAccLDAPAuthenticationBackendResourcePasswordConfig always names
	// its resource "pwd_test", regardless of which test function uses it.
	resourceName := "graylog_ldap_authentication_backend.pwd_test"
	title := acctest.RandomWithPrefix("tf-acc-ldap-backend-extclear")
	var backendID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: []resource.TestStep{
			// Create with a password set, capturing the ID for the
			// out-of-band mutation in the next step.
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourcePasswordConfig(title, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "system_user_password_set", "true"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources[resourceName]
						if !ok {
							return fmt.Errorf("resource not found: %s", resourceName)
						}
						backendID = rs.Primary.Attributes["id"]
						return nil
					},
				),
			},
			// Same Terraform config as the step above (nothing the user
			// wrote is changing), but the password was just cleared
			// directly via the API in PreConfig — the plan must still be
			// non-empty, proving the drift is detected rather than
			// silently accepted.
			{
				PreConfig: func() {
					backend, err := testAccClient().GetAuthenticationBackend(context.Background(), backendID)
					if err != nil || backend == nil {
						t.Fatalf("could not fetch backend %s to clear its password out-of-band: %v", backendID, err)
					}
					backend.Config.SystemUserPassword = ""
					if _, err := testAccClient().UpdateAuthenticationBackend(context.Background(), backendID, backend); err != nil {
						t.Fatalf("could not clear backend %s's password out-of-band: %v", backendID, err)
					}
				},
				Config:             testAccProviderConfig() + testAccLDAPAuthenticationBackendResourcePasswordConfig(title, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			// A real apply (not PlanOnly) actually resends the password
			// and fixes the drift back to true.
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourcePasswordConfig(title, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "system_user_password_set", "true"),
				),
			},
		},
	})
}

// TestAccLDAPAuthenticationBackendResourceEmptyPassword proves an
// explicit system_user_password_wo = "" (anonymous bind) is reported as
// system_user_password_set = false, both at plan time (ModifyPlan's
// proactive correction) and after apply (Graylog's real is_set) — the one
// assumption that correction depends on, checked here against a real
// Graylog response.
func TestAccLDAPAuthenticationBackendResourceEmptyPassword(t *testing.T) {
	resourceName := "graylog_ldap_authentication_backend.empty_pw_test"
	title := acctest.RandomWithPrefix("tf-acc-ldap-backend-emptypw")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccLDAPAuthenticationBackendResourceEmptyPasswordConfig(title),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue(resourceName, tfjsonpath.New("system_user_password_set"), knownvalue.Bool(false)),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "system_user_password_set", "false"),
				),
			},
		},
	})
}

func testAccLDAPAuthenticationBackendResourceEmptyPasswordConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_ldap_authentication_backend" "empty_pw_test" {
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

  system_user_password_wo         = ""
  system_user_password_wo_version = "1"
}
`, title)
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

func TestLdapPasswordIsSet(t *testing.T) {
	tests := []struct {
		name string
		raw  interface{}
		want bool
	}{
		{name: "is_set true", raw: map[string]interface{}{"is_set": true}, want: true},
		{name: "is_set false", raw: map[string]interface{}{"is_set": false}, want: false},
		{name: "is_set missing", raw: map[string]interface{}{}, want: false},
		{name: "is_set not a bool", raw: map[string]interface{}{"is_set": "true"}, want: false},
		{name: "nil", raw: nil, want: false},
		// Graylog never echoes the password itself, but a plain string
		// must not be read as "set" either.
		{name: "plain string", raw: "secret", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ldapPasswordIsSet(tt.raw); got != tt.want {
				t.Errorf("ldapPasswordIsSet(%#v) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestSetFullyKnown(t *testing.T) {
	tests := []struct {
		name string
		set  types.Set
		want bool
	}{
		{name: "unknown set", set: types.SetUnknown(types.StringType), want: false},
		{
			// Null is known: default_roles not set resolves to no IDs.
			name: "null set",
			set:  types.SetNull(types.StringType),
			want: true,
		},
		{name: "empty set", set: types.SetValueMust(types.StringType, []attr.Value{}), want: true},
		{
			name: "all elements known",
			set:  types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Reader")}),
			want: true,
		},
		{
			// e.g. default_roles = [graylog_role.new.id] with the role
			// not created yet.
			name: "one unknown element",
			set: types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("Reader"), types.StringUnknown(),
			}),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := setFullyKnown(tt.set); got != tt.want {
				t.Errorf("setFullyKnown() = %v, want %v", got, tt.want)
			}
		})
	}
}
