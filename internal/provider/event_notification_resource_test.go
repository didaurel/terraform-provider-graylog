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
					resource.TestCheckResourceAttr(resourceName, "config", `{"url":"https://example.invalid/webhook"}`),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// See TestAccEventNotificationResourceEmailType's
			// ImportState step for why "config" is excluded here too.
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"config"},
			},
		},
	})
}

// TestAccEventNotificationResourceWithSecretField proves the
// secret_config split works end-to-end, same proof structure as
// graylog_input's TestAccInputResourceWithSecretField: ExpectEmptyPlan
// after each apply shows there's no perpetual diff from a secret Graylog
// never echoes back in plain form, config never contains the secret key,
// and rotating the secret (new value, same version — since this
// notification type's Update unconditionally resends secret_config,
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
					resource.TestCheckNoResourceAttr(resourceName, "secret_config"),
					testAccCheckConfigExcludesKey(resourceName, "basic_auth"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Rotating the secret value without bumping the version:
			// Update always resends secret_config here, so this must
			// still apply correctly (the opposite of what graylog_input
			// would do, where an unchanged version means the secret is
			// never resent and the old value sticks server-side).
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceWithSecretConfig(title, "tf-acc-test-user:tf-acc-test-pass-2", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "secret_config"),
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

// TestAccEventNotificationResourceSecretClearingWarning proves
// ModifyPlan's secret_keys_set warning path doesn't regress into an
// error: a notification with a secret set, then planned again with
// secret_config removed entirely, must still produce a plan (not
// block it) — Graylog would silently clear "basic_auth" on an actual
// apply of this plan (confirmed empirically, see
// UpdateEventNotification's doc comment), which is exactly what the
// warning is for. There's no public testing API to assert a specific
// warning's text (same constraint as
// TestAccEventNotificationResourceDuplicateSecretKey), so this only
// proves the warning path is reachable without erroring; the warning
// text itself ("... is set on Graylog but not provided in
// secret_config ...") was confirmed by eye in this test's own `go
// test -v` output.
func TestAccEventNotificationResourceSecretClearingWarning(t *testing.T) {
	resourceName := "graylog_event_notification.secret_clearing"
	title := acctest.RandomWithPrefix("tf-acc-notif-secret-clear")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEventNotificationDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEventNotificationResourceSecretClearingConfig(title, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckTypeSetElemAttr(resourceName, "secret_keys_set.*", "basic_auth"),
				),
			},
			{
				Config:             testAccProviderConfig() + testAccEventNotificationResourceSecretClearingConfig(title, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccEventNotificationResourceSecretKeyInConfig mirrors
// TestAccInputResourceSecretKeyInConfiguration: proves ModifyPlan catches
// a secret key placed in "config" instead of "secret_config" before the
// notification is ever created.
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
// TestAccInputResourceDuplicateSecretKey: a key present in both "config"
// and "secret_config" only warns, it doesn't error the plan.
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
			// "config" is excluded from the comparison: an import's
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
				ImportStateVerifyIgnore: []string{"config"},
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
		config := rs.Primary.Attributes["config"]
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

  config = jsonencode({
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

  config = jsonencode({
    url = "https://example.invalid/webhook"
  })
}
`, title)
}

// testAccEventNotificationResourceSecretClearingConfig returns a
// http-notification-v1 config with secret_config set (withSecret=true)
// or omitted entirely (withSecret=false), title/type/config otherwise
// identical so the only real difference between the two plans is
// secret_config/secret_config_version.
func testAccEventNotificationResourceSecretClearingConfig(title string, withSecret bool) string {
	secretBlock := ""
	if withSecret {
		secretBlock = `
  secret_config = jsonencode({
    basic_auth = "tf-acc-test-user:tf-acc-test-pass"
  })
  secret_config_version = "1"
`
	}
	return fmt.Sprintf(`
resource "graylog_event_notification" "secret_clearing" {
  title = %q
  type  = "http-notification-v1"

  config = jsonencode({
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

  config = jsonencode({
    url                   = "https://example.invalid/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })

  secret_config = jsonencode({
    basic_auth = %q
  })
  secret_config_version = %q
}
`, title, basicAuth, version)
}

func testAccEventNotificationResourceEmailConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_event_notification" "email_test" {
  title = %q
  type  = "email-notification-v1"

  config = jsonencode({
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

  config = jsonencode({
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

  config = jsonencode({
    url                   = "https://example.invalid/webhook"
    api_key_as_header     = false
    api_key               = "duplicated-not-encrypted-value"
    skip_tls_verification = false
  })

  // "api_key" is not a secret field (per NotificationSecretKeys), so this
  // only exercises the duplicate-key warning, not the misplaced-secret
  // error.
  secret_config = jsonencode({
    basic_auth = "tf-acc-test-user:tf-acc-test-pass"
    api_key    = "duplicated-not-encrypted-value"
  })
  secret_config_version = "1"
}
`, title)
}
