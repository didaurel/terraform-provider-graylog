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

func TestAccEventNotificationResource(t *testing.T) {
	resourceName := "graylog_event_notification.test"
	title := acctest.RandomWithPrefix("tf-acc-notif")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceConfig(title, "https://example.invalid/webhook"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "http-notification-v1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceConfig(title, "https://example.invalid/webhook-updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
}

// TestAccEventNotificationResourceHTTPMinimal proves a config setting
// only "url" (the one field confirmed required for http-notification-v1
// — everything else has its own server-side default) doesn't get padded
// with api_key_as_header/api_key/skip_tls_verification on Read: the
// hybrid filterToReference uses the plan's own keys as reference, not
// client.NotificationConfigKeys' full registry, for a normal
// Create/Read/Update. Only an import (no reference to read from) falls
// back to the full registry — see this test's ImportState step.
func TestAccEventNotificationResourceHTTPMinimal(t *testing.T) {
	resourceName := "graylog_event_notification.http_minimal"
	title := acctest.RandomWithPrefix("tf-acc-notif-http-minimal")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceHTTPMinimalConfig(title),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "configuration", `{"url":"https://example.invalid/webhook"}`),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// See TestAccEventNotificationResourceEmailType's
			// ImportState step for why "configuration" is excluded here too.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"configuration"},
			},
		},
	})
}

// TestAccEventNotificationResourceWithSecretField proves the
// secret_configuration split works end-to-end, same proof structure as
// graylog_input's TestAccInputResourceWithSecretField: ExpectEmptyPlan
// after each apply shows there's no perpetual diff from a secret Graylog
// never echoes back in plain form, config never contains the secret key,
// and rotating the secret (new value, same version — since this
// notification type's Update unconditionally resends secret_configuration,
// unlike graylog_input) still applies cleanly.
func TestAccEventNotificationResourceWithSecretField(t *testing.T) {
	resourceName := "graylog_event_notification.secret_test"
	title := acctest.RandomWithPrefix("tf-acc-notif-secret")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceWithSecretConfig(title, "tf-acc-test-user:tf-acc-test-pass", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckNoResourceAttr(resourceName, "secret_configuration"),
					testAccCheckConfigExcludesKey(resourceName, "basic_auth"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Rotating the secret value without bumping the version:
			// Update always resends secret_configuration here, so this must
			// still apply correctly (the opposite of what graylog_input
			// would do, where an unchanged version means the secret is
			// never resent and the old value sticks server-side).
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceWithSecretConfig(title, "tf-acc-test-user:tf-acc-test-pass-2", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "secret_configuration"),
					testAccCheckConfigExcludesKey(resourceName, "basic_auth"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

// TestAccEventNotificationResourceSecretKeysSetTransitions proves both
// real transitions of "secret_keys_set" actually apply cleanly — not
// just plan: adding a secret ([] -> ["basic_auth"]) and Graylog truly
// clearing one on an Update that omits it (["basic_auth"] -> []).
// Audit n°16 found a real "Provider produced inconsistent result
// after apply" on both transitions: the schema's original
// UseStateForUnknown plan modifier forced the planned value to match
// the OLD state, but these two cases genuinely change the value —
// the fix was removing that modifier (see the schema's doc comment),
// and this test actually performing both transitions (not PlanOnly,
// which never runs the apply that would have caught it) is what
// would have caught the original bug. There's no public testing API
// to assert a specific warning's text (same constraint as
// TestAccEventNotificationResourceDuplicateSecretKey); the warning
// text itself ("... is set on Graylog but not provided in
// secret_configuration ...") was confirmed by eye via `TF_LOG=INFO`.
func TestAccEventNotificationResourceSecretKeysSetTransitions(t *testing.T) {
	resourceName := "graylog_event_notification.secret_clearing"
	title := acctest.RandomWithPrefix("tf-acc-notif-secret-clear")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			// Create without a secret.
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceSecretClearingConfig(title, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "secret_keys_set.#", "0"),
				),
			},
			// Add the secret: [] -> ["basic_auth"].
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceSecretClearingConfig(title, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(resourceName, "secret_keys_set.*", "basic_auth"),
				),
			},
			// Remove it again: Graylog actually clears it on this
			// Update (not just a plan-time warning) — ["basic_auth"] -> [].
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceSecretClearingConfig(title, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "secret_keys_set.#", "0"),
				),
			},
		},
	})
}

// TestAccEventNotificationResourceSecretKeyInConfig mirrors
// TestAccInputResourceSecretKeyInConfiguration: proves ModifyPlan catches
// a secret key placed in "configuration" instead of "secret_configuration"
// before the notification is ever created.
func TestAccEventNotificationResourceSecretKeyInConfig(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-notif-misplaced-secret")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			{
				Config:      testAccProviderConfig() + testAccEventNotificationResourceSecretKeyInConfigConfig(title),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"basic_auth" is a secret field`),
			},
		},
	})
}

// TestAccEventNotificationResourceDuplicateSecretKey mirrors
// TestAccInputResourceDuplicateSecretKey: a key present in both
// "configuration" and "secret_configuration" only warns, it doesn't error the
// plan.
func TestAccEventNotificationResourceDuplicateSecretKey(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-notif-dup-secret")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			{
				Config:             testAccProviderConfig() + testAccEventNotificationResourceDuplicateSecretKeyConfig(title),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccEventNotificationResourceEmailType proves a second
// notification type (email-notification-v1) round-trips cleanly:
// Graylog pads a minimal request's response back with ~25 extra
// server-default keys (confirmed empirically, 2026-12-13 — see
// client.NotificationConfigKeys' doc comment), and
// filterToReference must filter all of them out
// or this would produce a permanent diff, the same class of bug fixed
// for graylog_event_definition's aggregation-v1 padding.
func TestAccEventNotificationResourceEmailType(t *testing.T) {
	resourceName := "graylog_event_notification.email_test"
	title := acctest.RandomWithPrefix("tf-acc-notif-email")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceEmailConfig(title),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "email-notification-v1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// "configuration" is excluded from the comparison: an import's
			// first Read has no model to reference (see
			// filterToReference's doc comment), so it falls
			// back to client.NotificationConfigKeys' full key list
			// (~29 fields for email-notification-v1) rather than this
			// resource's own single-field config — producing extra
			// keys that don't match the pre-import state, even though
			// both are functionally equivalent and the next real
			// apply reconciles them to the user's actual config.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"configuration"},
			},
		},
	})
}

func testAccCheckConfigExcludesKey(resourceName, key string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		config := rs.Primary.Attributes["configuration"]
		if strings.Contains(config, key) {
			return fmt.Errorf("config unexpectedly contains %q: %s", key, config)
		}
		return nil
	}
}

func testAccCheckEventNotificationDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_event_notification" {
			continue
		}
		notification, err := testAccClient().GetEventNotification(context.Background(), rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking event notification %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if notification != nil {
			return fmt.Errorf("event notification %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccEventNotificationResourceConfig(title, webhookURL string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "test" {
  title = %q
  type  = "http-notification-v1"

  configuration = jsonencode({
    url                    = %q
    api_key_as_header      = false
    api_key                = ""
    skip_tls_verification  = false
  })
}
`, title, webhookURL)
}

func testAccEventNotificationResourceHTTPMinimalConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "http_minimal" {
  title = %q
  type  = "http-notification-v1"

  configuration = jsonencode({
    url = "https://example.invalid/webhook"
  })
}
`, title)
}

// testAccEventNotificationResourceSecretClearingConfig returns a
// http-notification-v1 config with secret_configuration set (withSecret=true)
// or omitted entirely (withSecret=false), title/type/config otherwise
// identical so the only real difference between the two plans is
// secret_configuration/secret_configuration_version.
func testAccEventNotificationResourceSecretClearingConfig(title string, withSecret bool) string {
	secretBlock := ""
	if withSecret {
		secretBlock = `
  secret_configuration = jsonencode({
    basic_auth = "tf-acc-test-user:tf-acc-test-pass"
  })
  secret_configuration_version = "1"
`
	}
	return fmt.Sprintf(`
resource "graylog_event_notification" "secret_clearing" {
  title = %q
  type  = "http-notification-v1"

  configuration = jsonencode({
    url                   = "https://example.invalid/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })
%s}
`, title, secretBlock)
}

func testAccEventNotificationResourceWithSecretConfig(title, basicAuth, version string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "secret_test" {
  title = %q
  type  = "http-notification-v1"

  configuration = jsonencode({
    url                   = "https://example.invalid/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })

  secret_configuration = jsonencode({
    basic_auth = %q
  })
  secret_configuration_version = %q
}
`, title, basicAuth, version)
}

func testAccEventNotificationResourceEmailConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "email_test" {
  title = %q
  type  = "email-notification-v1"

  configuration = jsonencode({
    email_recipients = ["tf-acc-test@example.invalid"]
  })
}
`, title)
}

func testAccEventNotificationResourceSecretKeyInConfigConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "misplaced_secret" {
  title = %q
  type  = "http-notification-v1"

  configuration = jsonencode({
    url                   = "https://example.invalid/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
    basic_auth            = "should-be-in-secret-config-instead"
  })
}
`, title)
}

func testAccEventNotificationResourceDuplicateSecretKeyConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "dup_secret" {
  title = %q
  type  = "http-notification-v1"

  configuration = jsonencode({
    url                   = "https://example.invalid/webhook"
    api_key_as_header     = false
    api_key               = "duplicated-not-encrypted-value"
    skip_tls_verification = false
  })

  // "api_key" is not a secret field (per NotificationSecretKeys), so this
  // only exercises the duplicate-key warning, not the misplaced-secret
  // error.
  secret_configuration = jsonencode({
    basic_auth = "tf-acc-test-user:tf-acc-test-pass"
    api_key    = "duplicated-not-encrypted-value"
  })
  secret_configuration_version = "1"
}
`, title)
}
