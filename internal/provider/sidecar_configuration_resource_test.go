package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestAccSidecarConfigurationResource creates a variable and a
// configuration for the built-in filebeat collector whose template uses
// it, renames the variable (Graylog rewrites the template, and the plan
// does the same through reference), changes tags and color, and imports
// both. Destroy must delete the configuration before the variable.
func TestAccSidecarConfigurationResource(t *testing.T) {
	configName := "graylog_sidecar_configuration.test"
	variableName := "graylog_sidecar_configuration_variable.test"
	suffix := acctest.RandString(8)
	config := func(variable, color, tags string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
data "graylog_sidecar_collector" "filebeat" {
  name                  = "filebeat"
  node_operating_system = "linux"
}

resource "graylog_sidecar_configuration_variable" "test" {
  name        = %[1]q
  description = "Created by an acceptance test"
  content     = "/var/log/tf-acc"
}

resource "graylog_sidecar_configuration" "test" {
  name         = "tf-acc-configuration-%[2]s"
  collector_id = data.graylog_sidecar_collector.filebeat.id
  color        = %[3]q
  tags         = %[4]s
  template     = <<-EOT
    filebeat.inputs:
      - type: filestream
        id: tf-acc
        paths:
          - ${graylog_sidecar_configuration_variable.test.reference}/*.log
    fields:
      node: $${sidecar.nodeName}
  EOT
}
`, variable, suffix, color, tags)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckSidecarConfigurationDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("tf_acc_dir_"+suffix, "#ffffff", `["tf-acc"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(variableName, "reference", "${user.tf_acc_dir_"+suffix+"}"),
					resource.TestCheckResourceAttrSet(configName, "id"),
					resource.TestCheckResourceAttrPair(configName, "collector_id", "data.graylog_sidecar_collector.filebeat", "id"),
					resource.TestCheckResourceAttr(configName, "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr(configName, "tags.*", "tf-acc"),
					func(s *terraform.State) error {
						template := s.RootModule().Resources[configName].Primary.Attributes["template"]
						for _, want := range []string{"${user.tf_acc_dir_" + suffix + "}/*.log", "node: ${sidecar.nodeName}"} {
							if !strings.Contains(template, want) {
								return fmt.Errorf("template %q doesn't contain %q", template, want)
							}
						}
						return nil
					},
				),
			},
			{ResourceName: configName, ImportState: true, ImportStateVerify: true},
			// After an import, content stays null until the next apply.
			{ResourceName: variableName, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"content"}},
			{
				Config: config("tf_acc_renamed_"+suffix, "#ff0000", `["tf-acc", "tf-acc-2"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(variableName, "reference", "${user.tf_acc_renamed_"+suffix+"}"),
					resource.TestCheckResourceAttr(configName, "color", "#ff0000"),
					resource.TestCheckResourceAttr(configName, "tags.#", "2"),
					func(s *terraform.State) error {
						c, err := testAccClient().GetSidecarConfiguration(context.Background(), s.RootModule().Resources[configName].Primary.ID)
						if err != nil {
							return err
						}
						if !strings.Contains(c.Template, "${user.tf_acc_renamed_"+suffix+"}") {
							return fmt.Errorf("template in Graylog doesn't use the renamed variable: %q", c.Template)
						}
						return nil
					},
				),
			},
			{
				Config: config("tf_acc_renamed_"+suffix, "#ff0000", `[]`),
				Check:  resource.TestCheckResourceAttr(configName, "tags.#", "0"),
			},
		},
	})
}

func testAccCheckSidecarConfigurationDestroy(s *terraform.State) error {
	ctx := context.Background()
	for _, rs := range s.RootModule().Resources {
		var gone bool
		var err error
		switch rs.Type {
		case "graylog_sidecar_configuration":
			c, e := testAccClient().GetSidecarConfiguration(ctx, rs.Primary.ID)
			gone, err = c == nil, e
		case "graylog_sidecar_configuration_variable":
			v, e := testAccClient().GetSidecarConfigurationVariable(ctx, rs.Primary.ID)
			gone, err = v == nil, e
		default:
			continue
		}
		if err != nil {
			return fmt.Errorf("error checking %s %s was destroyed: %w", rs.Type, rs.Primary.ID, err)
		}
		if !gone {
			return fmt.Errorf("%s %s still exists in Graylog", rs.Type, rs.Primary.ID)
		}
	}
	return nil
}

// TestAccSidecarConfigurationValidation checks the plan-time checks.
func TestAccSidecarConfigurationValidation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_configuration_variable" "test" {
  name    = "1starts_with_digit"
  content = "x"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError(`can't start with a digit`),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_configuration" "test" {
  name         = "a|b"
  collector_id = "c1"
  template     = "x"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError(`can't be empty or contain`),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_configuration" "test" {
  name         = "ok"
  collector_id = "c1"
  color        = "red"
  template     = "x"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError(`must be a #rrggbb color`),
			},
		},
	})
}

func TestVariableReferenceModifier(t *testing.T) {
	ctx := context.Background()
	var rs fwresource.SchemaResponse
	NewSidecarConfigurationVariableResource().Schema(ctx, fwresource.SchemaRequest{}, &rs)
	for _, tt := range []struct {
		name types.String
		want types.String
	}{
		{types.StringValue("log_dir"), types.StringValue("${user.log_dir}")},
		{types.StringUnknown(), types.StringUnknown()},
	} {
		plan := tfsdk.Plan{Schema: rs.Schema}
		if diags := plan.Set(ctx, sidecarConfigurationVariableModel{
			ID: types.StringUnknown(), Name: tt.name, Description: types.StringValue(""),
			Content: types.StringValue("x"), Reference: types.StringUnknown(),
		}); diags.HasError() {
			t.Fatal(diags)
		}
		req := planmodifier.StringRequest{Path: path.Root("reference"), Plan: plan, PlanValue: types.StringUnknown()}
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		variableReferenceModifier{}.PlanModifyString(ctx, req, resp)
		if resp.Diagnostics.HasError() || !resp.PlanValue.Equal(tt.want) {
			t.Errorf("name %v: reference = %v (%v), want %v", tt.name, resp.PlanValue, resp.Diagnostics, tt.want)
		}
	}
}

func TestSidecarDeleteHints(t *testing.T) {
	inUse := errors.New(`API error 400: {"failed":true,"errors":{"name":["Variable is still used in the following configurations: c1"]}}`)
	if got := sidecarVariableDeleteHint(inUse, "log_dir"); !strings.Contains(got, "Remove ${user.log_dir} from those templates") {
		t.Errorf("variable hint = %q", got)
	}
	configInUse := errors.New(`API error 400: {"type":"ApiError","message":"Configuration still in use, cannot delete."}`)
	if got := sidecarConfigurationDeleteHint(configInUse); !strings.Contains(got, "Unassign it first") {
		t.Errorf("configuration hint = %q", got)
	}
	other := errors.New("API error 500: boom")
	if sidecarVariableDeleteHint(other, "x") != "" || sidecarConfigurationDeleteHint(other) != "" {
		t.Error("hint for an unrelated error")
	}
}

// TestAccSidecarConfigurationVariableWriteOnly checks that content_wo
// reaches Graylog but not the state, that an update leaving it unchanged
// keeps Graylog's value, and that bumping content_wo_version sends a new
// one.
func TestAccSidecarConfigurationVariableWriteOnly(t *testing.T) {
	name := "graylog_sidecar_configuration_variable.test"
	variable := "tf_acc_wo_" + acctest.RandString(8)
	config := func(description, content, version string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_sidecar_configuration_variable" "test" {
  name               = %q
  description        = %q
  content_wo         = %q
  content_wo_version = %q
}
`, variable, description, content, version)
	}
	plainConfig := func(content string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_sidecar_configuration_variable" "test" {
  name        = %q
  description = "second"
  content     = %q
}
`, variable, content)
	}
	stored := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			v, err := testAccClient().GetSidecarConfigurationVariable(context.Background(), s.RootModule().Resources[name].Primary.ID)
			if err != nil {
				return err
			}
			if v == nil || v.Content != want {
				return fmt.Errorf("Graylog's content = %+v, want %q", v, want)
			}
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckSidecarConfigurationDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("first", "secret-1", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "content"),
					resource.TestCheckNoResourceAttr(name, "content_wo"),
					stored("secret-1"),
				),
			},
			{
				// content_wo changes but not its version: not applied, and
				// the description update keeps Graylog's value.
				Config: config("second", "secret-2", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "description", "second"),
					stored("secret-1"),
				),
			},
			{
				Config: config("second", "secret-2", "2"),
				Check:  stored("secret-2"),
			},
			{
				// An import doesn't bring the value into the state.
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"content_wo_version"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if content, ok := states[0].Attributes["content"]; ok {
						return fmt.Errorf("imported state has content %q", content)
					}
					return nil
				},
			},
			{
				// From content_wo to content.
				Config: plainConfig("plain-3"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "content", "plain-3"),
					resource.TestCheckNoResourceAttr(name, "content_wo_version"),
					stored("plain-3"),
				),
			},
			{
				// Back to content_wo, without changing the version used
				// before: switching sends content_wo anyway, and content
				// leaves the state.
				Config: config("second", "secret-4", "2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "content"),
					stored("secret-4"),
				),
			},
		},
	})
}

func TestAccSidecarConfigurationVariableContentValidation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_configuration_variable" "test" {
  name = "no_content"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError("Set content, or content_wo for a secret."),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_configuration_variable" "test" {
  name       = "both"
  content    = "a"
  content_wo = "b"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError("Set only one of content and content_wo."),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_configuration_variable" "test" {
  name               = "version"
  content            = "a"
  content_wo_version = "1"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError("content_wo_version only applies to content_wo."),
			},
		},
	})
}
