package provider

// Migration tests for the 0.2.0 schema version bump: each resource is
// created with the last 0.1.x release from the registry (network access
// needed, TF_ACC only), then planned with this provider. The plan must be
// empty: the v0 -> v1 state upgrade (state_upgrade.go) renames the
// attributes in state, so nothing changes in Graylog.

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// v0ProviderVersion is the 0.1.x release migrated from.
const v0ProviderVersion = "0.1.9"

var testAccV0Providers = map[string]resource.ExternalProvider{
	"graylog": {Source: "didaurel/graylog", VersionConstraint: v0ProviderVersion},
}

// toV0Config rewrites a 0.2.0 config back to 0.1.x attribute names, only for
// the top-level attributes (2-space indent) of resource blocks of type
// resourceType: renames maps the 0.2.0 name to the 0.1.x one.
func toV0Config(t *testing.T, hcl, resourceType string, renames map[string]string) string {
	t.Helper()
	header := regexp.MustCompile(`(?m)^resource "` + regexp.QuoteMeta(resourceType) + `" "[^"]+" \{$`)
	lines := strings.Split(hcl, "\n")
	inBlock, found := false, false
	for i, line := range lines {
		switch {
		case header.MatchString(line):
			inBlock, found = true, true
		case inBlock && line == "}":
			inBlock = false
		case inBlock:
			for newName, oldName := range renames {
				prefix := "  " + newName
				if strings.HasPrefix(line, prefix) && strings.HasPrefix(strings.TrimLeft(line[len(prefix):], " "), "=") {
					lines[i] = "  " + oldName + line[len(prefix):]
				}
			}
		}
	}
	if !found {
		t.Fatalf("no resource %q block in config", resourceType)
	}
	return strings.Join(lines, "\n")
}

// testAccMigrationSteps creates the resource with 0.1.x using v0Config,
// then checks this provider plans no change with newConfig.
func testAccMigrationSteps(v0Config, newConfig string, checks ...resource.TestCheckFunc) []resource.TestStep {
	return testAccMigrationStepsFrom(testAccV0Providers, v0Config, newConfig, checks...)
}

// testAccMigrationStepsFrom creates the resource with the given released
// provider using oldConfig, then checks this provider plans no change with
// newConfig.
func testAccMigrationStepsFrom(released map[string]resource.ExternalProvider, oldConfig, newConfig string, checks ...resource.TestCheckFunc) []resource.TestStep {
	return []resource.TestStep{
		{
			ExternalProviders: released,
			Config:            testAccProviderConfig() + oldConfig,
		},
		{
			ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
			Config:                   testAccProviderConfig() + newConfig,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.ComposeAggregateTestCheckFunc(checks...),
		},
	}
}

var (
	v1ToV0Config       = map[string]string{"configuration": "config"}
	v1ToV0SecretConfig = map[string]string{
		"configuration":                "config",
		"secret_configuration":         "secret_config",
		"secret_configuration_version": "secret_config_version",
	}
)

// replaceOnce replaces the single occurrence of old in s (for 0.1.x
// attributes whose value changed too, which toV0Config can't express).
func replaceOnce(t *testing.T, s, old, replacement string) string {
	t.Helper()
	if n := strings.Count(s, old); n != 1 {
		t.Fatalf("%q found %d times in config, want 1", old, n)
	}
	return strings.Replace(s, old, replacement, 1)
}

// TestAccMigrationV0EventDefinition covers both v0 transforms chained in
// one upgrader: config -> configuration and state "DISABLED" -> enabled
// false.
func TestAccMigrationV0EventDefinition(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-mig-eventdef")
	cfg := testAccEventDefinitionResourceThresholdConfig(title)
	v0 := toV0Config(t, cfg, "graylog_event_definition", v1ToV0Config)
	v0 = replaceOnce(t, v0, "  enabled  = false\n", "  state    = \"DISABLED\"\n")
	name := "graylog_event_definition.threshold"
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		CheckDestroy: testAccCheckEventDefinitionDestroy,
		Steps: testAccMigrationSteps(v0, cfg,
			resource.TestCheckResourceAttrSet(name, "configuration"),
			resource.TestCheckResourceAttr(name, "enabled", "false"),
		),
	})
}

// TestAccMigrationV0Stream uses a paused stream, so the disabled ->
// enabled inversion is actually exercised (disabled = true -> enabled =
// false).
func TestAccMigrationV0Stream(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-mig-stream")
	cfg := testAccStreamResourceConfig(title, "Created by a migration test", false)
	v0 := replaceOnce(t, cfg, "  enabled     = false\n", "  disabled    = true\n")
	name := "graylog_stream.test"
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		CheckDestroy: testAccCheckStreamDestroy,
		Steps: testAccMigrationSteps(v0, cfg,
			resource.TestCheckResourceAttr(name, "enabled", "false"),
			resource.TestCheckResourceAttr(name, "default", "false"),
			resource.TestCheckResourceAttr(name, "editable", "true"),
			resource.TestCheckNoResourceAttr(name, "disabled"),
		),
	})
}

// TestAccMigrationV0IndexSet: creation_date (computed) -> created_at, no
// config change.
func TestAccMigrationV0IndexSet(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-mig-indexset")
	cfg := testAccIndexSetResourceConfig(title, title, "Created by a migration test", 20)
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: testAccMigrationSteps(cfg, cfg,
			resource.TestCheckResourceAttrSet("graylog_index_set.test", "created_at"),
			resource.TestCheckNoResourceAttr("graylog_index_set.test", "creation_date"),
		),
	})
}

// TestAccMigrationV04IndexSet: 0.5.0 reworked graylog_index_set's
// rotation and retention (every strategy, data tiering) without a schema
// version bump. An index set created with 0.4.0's attributes must plan no
// change.
func TestAccMigrationV04IndexSet(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-mig04-indexset")
	cfg := testAccIndexSetResourceConfig(title, title, "Created by a migration test", 20)
	name := "graylog_index_set.test"
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: testAccMigrationStepsFrom(map[string]resource.ExternalProvider{
			"graylog": {Source: "didaurel/graylog", VersionConstraint: "0.4.0"},
		}, cfg, cfg,
			resource.TestCheckResourceAttr(name, "rotation_min_lifetime", "P30D"),
			resource.TestCheckResourceAttr(name, "rotation_max_lifetime", "P40D"),
			resource.TestCheckResourceAttr(name, "max_number_of_indices", "20"),
		),
	})
}

func TestAccMigrationV0EventNotification(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-mig-notif")
	cfg := testAccEventNotificationResourceWithSecretConfig(title, "tf-acc-test-user:tf-acc-test-pass", "1")
	name := "graylog_event_notification.secret_test"
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: testAccMigrationSteps(
			toV0Config(t, cfg, "graylog_event_notification", v1ToV0SecretConfig), cfg,
			resource.TestCheckResourceAttrSet(name, "configuration"),
			resource.TestCheckResourceAttr(name, "secret_configuration_version", "1"),
			resource.TestCheckTypeSetElemAttr(name, "secret_keys_set.*", "basic_auth"),
		),
	})
}

func TestAccMigrationV0LookupCache(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-mig-cache")
	cfg := testAccLookupCacheResourceConfig(name, 1000)
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: testAccMigrationSteps(
			toV0Config(t, cfg, "graylog_lookup_cache", v1ToV0Config), cfg,
			resource.TestCheckResourceAttrSet("graylog_lookup_cache.test", "configuration"),
		),
	})
}

func TestAccMigrationV0LookupDataAdapter(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-mig-adapter")
	cfg := testAccLookupDataAdapterResourceSecretConfigConfig(name, "/tmp/tf-acc-lookup-secret.csv", "v1")
	res := "graylog_lookup_data_adapter.secret_test"
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: testAccMigrationSteps(
			toV0Config(t, cfg, "graylog_lookup_data_adapter", v1ToV0SecretConfig), cfg,
			resource.TestCheckResourceAttrSet(res, "configuration"),
			resource.TestCheckResourceAttr(res, "secret_configuration_version", "v1"),
			resource.TestCheckTypeSetElemAttr(res, "secret_keys_set.*", "path"),
		),
	})
}

func TestAccMigrationV0Extractor(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-mig-extractor")
	port := 20000 + rand.Intn(10000)
	cfg := testAccExtractorResourceConfig(base, base, port)
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: testAccMigrationSteps(
			toV0Config(t, cfg, "graylog_extractor", map[string]string{"configuration": "extractor_config"}), cfg,
			resource.TestCheckResourceAttrSet("graylog_extractor.test", "configuration"),
		),
	})
}

// TestToV0Config checks the HCL rewrite itself: only the targeted
// resource's own top-level attributes are renamed.
func TestToV0Config(t *testing.T) {
	in := `
resource "graylog_input" "i" {
  configuration = jsonencode({})
}

resource "graylog_extractor" "e" {
  configuration   = jsonencode({
    configuration = "nested, untouched"
  })
  configuration_x = 1
}
`
	want := `
resource "graylog_input" "i" {
  configuration = jsonencode({})
}

resource "graylog_extractor" "e" {
  extractor_config   = jsonencode({
    configuration = "nested, untouched"
  })
  configuration_x = 1
}
`
	if got := toV0Config(t, in, "graylog_extractor", map[string]string{"configuration": "extractor_config"}); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestAccMigrationV0LDAPDefaultRoles: a 0.1.9 configuration giving
// default_roles as role IDs (what 0.1.9's documentation said) plans no
// change with 0.2.0, which also accepts names. No schema version change
// here, only the new computed default_role_ids.
func TestAccMigrationV0LDAPDefaultRoles(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-mig-ldap")
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test, TF_ACC not set") // the config needs a live role ID
	}
	readerID, err := testAccClient().GetRoleID(context.Background(), "Reader")
	if err != nil || readerID == "" {
		t.Fatalf("could not look up the Reader role ID: %v", err)
	}
	cfg := testAccLDAPDefaultRolesConfig(title, acctest.RandomWithPrefix("tf-acc-mig-ldap-role"), fmt.Sprintf("[%q]", readerID))
	name := "graylog_ldap_authentication_backend.roles"
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		CheckDestroy: testAccCheckLDAPAuthenticationBackendDestroy,
		Steps: testAccMigrationSteps(cfg, cfg,
			resource.TestCheckTypeSetElemAttr(name, "default_roles.*", readerID),
			resource.TestCheckTypeSetElemAttr(name, "default_role_ids.*", readerID),
		),
	})
}
