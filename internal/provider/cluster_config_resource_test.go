package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const sidecarConfigClass = "org.graylog.plugins.sidecar.system.SidecarConfiguration"

// TestAccClusterConfigResource manages sidecar settings: with nothing
// stored, an incomplete config is refused with an explanation; a complete
// one is stored; import takes every property; an update setting one
// property keeps the others (merge). The original entry is restored
// afterwards: destroying the resource leaves it as is.
func TestAccClusterConfigResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testAccPreCheck(t)
	ctx := context.Background()
	original, err := testAccClient().GetClusterConfig(ctx, sidecarConfigClass)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var err error
		if original == nil {
			err = testAccClient().DeleteClusterConfig(ctx, sidecarConfigClass)
		} else {
			err = testAccClient().UpdateClusterConfig(ctx, sidecarConfigClass, original)
		}
		if err != nil {
			t.Errorf("restoring cluster config %s: %v", sidecarConfigClass, err)
		}
	})

	name := "graylog_cluster_config.test"
	config := func(properties string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_cluster_config" "test" {
  class  = %q
  config = jsonencode({
%s
  })
}
`, sidecarConfigClass, properties)
	}
	stored := func(key, want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			c, err := testAccClient().GetClusterConfig(ctx, sidecarConfigClass)
			if err != nil {
				return err
			}
			if got := fmt.Sprint(c[key]); got != want {
				return fmt.Errorf("stored %s = %s, want %s", key, got, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					if err := testAccClient().DeleteClusterConfig(ctx, sidecarConfigClass); err != nil {
						t.Fatal(err)
					}
				},
				Config:      config(`    sidecar_send_status = false`),
				ExpectError: wrappedError("Nothing is stored for this class yet"),
			},
			{
				Config: config(`
    sidecar_expiration_threshold = "P14D"
    sidecar_inactive_threshold   = "PT2M"
    sidecar_send_status          = false`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", sidecarConfigClass),
					stored("sidecar_expiration_threshold", "P14D"),
					stored("sidecar_send_status", "false"),
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"config"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					// Every property, including the defaulted ones.
					config := states[0].Attributes["config"]
					for _, key := range []string{"sidecar_expiration_threshold", "sidecar_update_interval", "sidecar_configuration_override"} {
						if !strings.Contains(config, `"`+key+`"`) {
							return fmt.Errorf("imported config %s doesn't contain %s", config, key)
						}
					}
					return nil
				},
			},
			{
				Config: config(`    sidecar_send_status = true`),
				Check: resource.ComposeAggregateTestCheckFunc(
					stored("sidecar_send_status", "true"),
					stored("sidecar_expiration_threshold", "P14D"),
				),
			},
		},
	})
}

func TestAccClusterConfigValidation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "graylog_cluster_config" "test" {
  class  = "SidecarConfiguration"
  config = jsonencode({ a = 1 })
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError("must be a fully qualified Java class name"),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_cluster_config" "test" {
  class  = "org.graylog2.Example"
  config = jsonencode([1])
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError("config must be a JSON object"),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_cluster_config" "test" {
  class  = "org.graylog2.NoSuchClusterConfig"
  config = jsonencode({ a = 1 })
}
`,
				ExpectError: wrappedError("Graylog doesn't know the class org.graylog2.NoSuchClusterConfig"),
			},
		},
	})
}

func TestClusterConfigHelpers(t *testing.T) {
	if _, err := decodeClusterConfig(`{}`); err == nil {
		t.Error("empty object accepted")
	}
	if _, err := decodeClusterConfig(`null`); err == nil {
		t.Error("null accepted")
	}
	if got, err := decodeClusterConfig(`{"a":1}`); err != nil || got["a"] != float64(1) {
		t.Errorf("decodeClusterConfig = (%v, %v)", got, err)
	}

	got := differingProperties(
		map[string]any{"a": "P1D", "b": map[string]any{"x": 1.0}},
		map[string]any{"a": "P1D", "b": map[string]any{"x": 2.0}, "c": true},
	)
	if strings.Join(got, ",") != "b,c" {
		t.Errorf("differingProperties = %v, want [b c]", got)
	}

	parse := errors.New(`API error 400: {"type":"ApiError","message":"Couldn't parse cluster configuration \"x\". The problem was : missing"}`)
	if hint := clusterConfigErrorHint(parse, "x", true); !strings.Contains(hint, "Nothing is stored") {
		t.Errorf("hint with nothing stored = %q", hint)
	}
	if hint := clusterConfigErrorHint(parse, "x", false); hint != "" {
		t.Errorf("hint with an entry stored = %q", hint)
	}
	if hint := clusterConfigErrorHint(errors.New("API error 404: no class"), "x", false); !strings.Contains(hint, "doesn't know the class x") {
		t.Errorf("404 hint = %q", hint)
	}
}

// TestAccClusterConfigResetOnDestroy checks that reset_on_destroy deletes
// the entry on destroy. The original entry is restored afterwards.
func TestAccClusterConfigResetOnDestroy(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testAccPreCheck(t)
	ctx := context.Background()
	original, err := testAccClient().GetClusterConfig(ctx, sidecarConfigClass)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if original == nil {
			return
		}
		if err := testAccClient().UpdateClusterConfig(ctx, sidecarConfigClass, original); err != nil {
			t.Errorf("restoring cluster config %s: %v", sidecarConfigClass, err)
		}
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			stored, err := testAccClient().GetClusterConfig(ctx, sidecarConfigClass)
			if err != nil {
				return err
			}
			if stored != nil {
				return fmt.Errorf("cluster config %s still stored after destroy: %v", sidecarConfigClass, stored)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_cluster_config" "test" {
  class            = %q
  reset_on_destroy = true
  config = jsonencode({
    sidecar_expiration_threshold = "P14D"
    sidecar_inactive_threshold   = "PT2M"
  })
}
`, sidecarConfigClass),
				Check: resource.TestCheckResourceAttr("graylog_cluster_config.test", "reset_on_destroy", "true"),
			},
		},
	})
}
