package provider

import (
	"context"
	"math/rand"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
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
