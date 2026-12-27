package provider

import (
	"context"
	"math/rand"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestCompositeIdentityImportIDs(t *testing.T) {
	ctx := context.Background()
	ident := streamRuleIdentity
	identity := func(parent, child *string) *tfsdk.ResourceIdentity {
		str := func(v *string) tftypes.Value {
			if v == nil {
				return tftypes.NewValue(tftypes.String, nil)
			}
			return tftypes.NewValue(tftypes.String, *v)
		}
		s := ident.schema()
		return &tfsdk.ResourceIdentity{
			Schema: s,
			Raw: tftypes.NewValue(s.Type().TerraformType(ctx), map[string]tftypes.Value{
				"stream_id": str(parent),
				"rule_id":   str(child),
			}),
		}
	}
	p := func(s string) *string { return &s }

	tests := []struct {
		name          string
		req           resource.ImportStateRequest
		parent, child string
		wantErr       string
	}{
		{name: "id", req: resource.ImportStateRequest{ID: "s1/r1"}, parent: "s1", child: "r1"},
		{name: "id with slash in child", req: resource.ImportStateRequest{ID: "s1/r/1"}, parent: "s1", child: "r/1"},
		{name: "id without slash", req: resource.ImportStateRequest{ID: "s1"}, wantErr: "stream_id/rule_id"},
		{name: "id with empty parent", req: resource.ImportStateRequest{ID: "/r1"}, wantErr: "stream_id/rule_id"},
		{name: "id with empty child", req: resource.ImportStateRequest{ID: "s1/"}, wantErr: "stream_id/rule_id"},
		{name: "identity", req: resource.ImportStateRequest{Identity: identity(p("s1"), p("r1"))}, parent: "s1", child: "r1"},
		{name: "identity missing child", req: resource.ImportStateRequest{Identity: identity(p("s1"), nil)}, wantErr: "Both stream_id and rule_id"},
		{name: "identity with empty parent", req: resource.ImportStateRequest{Identity: identity(p(""), p("r1"))}, wantErr: "Both stream_id and rule_id"},
		{name: "neither", req: resource.ImportStateRequest{}, wantErr: "either an ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent, child, diags := ident.importIDs(ctx, tt.req)
			if tt.wantErr != "" {
				if !diags.HasError() {
					t.Fatalf("no error, want one containing %q", tt.wantErr)
				}
				if got := diags.Errors()[0].Detail(); !strings.Contains(got, tt.wantErr) {
					t.Fatalf("error %q, want it to contain %q", got, tt.wantErr)
				}
				return
			}
			if diags.HasError() {
				t.Fatalf("unexpected error: %v", diags)
			}
			if parent != tt.parent || child != tt.child {
				t.Fatalf("got (%q, %q), want (%q, %q)", parent, child, tt.parent, tt.child)
			}
		})
	}
}

// TestCompositeIdentityRemove covers a Read that finds the object gone
// while no identity was stored (Terraform/OpenTofu below 1.12, or state
// from an older provider version): the framework rejects a null identity
// after Read, even when the resource is removed.
func TestCompositeIdentityRemove(t *testing.T) {
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	(&streamRuleResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	idSchema := streamRuleIdentity.schema()

	resp := resource.ReadResponse{
		State:    tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)},
		Identity: &tfsdk.ResourceIdentity{Schema: idSchema, Raw: tftypes.NewValue(idSchema.Type().TerraformType(ctx), nil)},
	}
	streamRuleIdentity.remove(ctx, &resp, "s1", "r1")

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected error: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Errorf("state not removed: %v", resp.State.Raw)
	}
	var streamID, ruleID types.String
	resp.Identity.GetAttribute(ctx, path.Root("stream_id"), &streamID)
	resp.Identity.GetAttribute(ctx, path.Root("rule_id"), &ruleID)
	if streamID.ValueString() != "s1" || ruleID.ValueString() != "r1" {
		t.Errorf("identity = (%q, %q), want (s1, r1)", streamID.ValueString(), ruleID.ValueString())
	}
}

// testAccIdentitySteps creates the resource, checks its identity matches
// its state, then imports it with an import block using that identity:
// the import plan must be empty. Resource identity needs Terraform or
// OpenTofu 1.12; older versions run the resource's other tests, which
// check they ignore the identity.
func testAccIdentitySteps(config, resourceName string, identityToState map[string]string) []tfresource.TestStep {
	var checks []statecheck.StateCheck
	for identityAttr, stateAttr := range identityToState {
		checks = append(checks, statecheck.ExpectIdentityValueMatchesStateAtPath(resourceName, tfjsonpath.New(identityAttr), tfjsonpath.New(stateAttr)))
	}
	return []tfresource.TestStep{
		{
			Config:            config,
			ConfigStateChecks: checks,
		},
		{
			ResourceName:    resourceName,
			ImportState:     true,
			ImportStateKind: tfresource.ImportBlockWithResourceIdentity,
		},
	}
}

var testAccIdentityVersionChecks = []tfversion.TerraformVersionCheck{
	tfversion.SkipBelow(tfversion.Version1_12_0),
}

func TestAccStreamRuleResourceIdentity(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-stream-rule-identity")
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   testAccIdentityVersionChecks,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamRuleDestroy,
		Steps: testAccIdentitySteps(
			testAccProviderConfig()+testAccStreamRuleResourceConfig(base, "facility", 1, "audit", false, "Created by an acceptance test"),
			"graylog_stream_rule.test",
			map[string]string{"stream_id": "stream_id", "rule_id": "id"},
		),
	})
}

func TestAccExtractorResourceIdentity(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-extractor-identity")
	port := 20000 + rand.Intn(10000)
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   testAccIdentityVersionChecks,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckExtractorDestroy,
		Steps: testAccIdentitySteps(
			testAccProviderConfig()+testAccExtractorResourceConfig(base, base, port),
			"graylog_extractor.test",
			map[string]string{"input_id": "input_id", "extractor_id": "id"},
		),
	})
}

func TestAccStreamOutputResourceIdentity(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-stream-output-identity")
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   testAccIdentityVersionChecks,
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamOutputDestroy,
		Steps: testAccIdentitySteps(
			testAccProviderConfig()+testAccStreamOutputResourceConfig(base, "a"),
			"graylog_stream_output.test",
			map[string]string{"stream_id": "stream_id", "output_id": "output_id"},
		),
	})
}

// TestAccStreamRuleIdentityFromOldStateObjectDeleted: a rule created with
// 0.3.0 (no identity stored) and then deleted outside Terraform must be
// planned for re-creation by this version, not fail the refresh; the
// re-created rule then gets its identity.
func TestAccStreamRuleIdentityFromOldStateObjectDeleted(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-stream-rule-identity-old")
	resourceName := "graylog_stream_rule.test"
	config := testAccProviderConfig() + testAccStreamRuleResourceConfig(base, "facility", 1, "audit", false, "Created by an acceptance test")
	var streamID, ruleID string

	tfresource.Test(t, tfresource.TestCase{
		PreCheck:               func() { testAccPreCheck(t) },
		TerraformVersionChecks: testAccIdentityVersionChecks,
		CheckDestroy:           testAccCheckStreamRuleDestroy,
		Steps: []tfresource.TestStep{
			{
				ExternalProviders: map[string]tfresource.ExternalProvider{
					"graylog": {Source: "didaurel/graylog", VersionConstraint: "0.3.0"},
				},
				Config: config,
				Check: func(s *terraform.State) error {
					attrs := s.RootModule().Resources[resourceName].Primary.Attributes
					streamID, ruleID = attrs["stream_id"], attrs["id"]
					return nil
				},
			},
			{
				PreConfig: func() {
					if err := testAccClient().DeleteStreamRule(context.Background(), streamID, ruleID); err != nil {
						t.Fatalf("deleting the rule outside Terraform: %v", err)
					}
				},
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Config:                   config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentityValueMatchesStateAtPath(resourceName, tfjsonpath.New("stream_id"), tfjsonpath.New("stream_id")),
					statecheck.ExpectIdentityValueMatchesStateAtPath(resourceName, tfjsonpath.New("rule_id"), tfjsonpath.New("id")),
				},
			},
		},
	})
}
