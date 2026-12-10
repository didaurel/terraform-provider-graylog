// provider_test.go - Shared harness for acceptance tests
//
// The provider is served directly in memory (protocol v6), not through a
// compiled binary or dev_overrides — this is the standard
// terraform-plugin-testing approach, and works independently of any
// examples/ or dev/ playground.
package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// testAccProtoV6ProviderFactories registers the provider under the name
// "graylog", exactly as in a real .tf file's required_providers.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"graylog": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccPreCheck verifies the environment needed for acceptance tests is
// ready before any test runs — fails fast with a clear message instead of
// letting the first test fail on an opaque Graylog error.
func testAccPreCheck(t *testing.T) {
	if os.Getenv("GRAYLOG_ENDPOINT") == "" {
		t.Fatal("GRAYLOG_ENDPOINT must be set for acceptance tests")
	}
	if os.Getenv("GRAYLOG_TOKEN") == "" {
		t.Fatal("GRAYLOG_TOKEN must be set for acceptance tests")
	}
}

// testAccProviderConfig generates the "provider" HCL block — prefix every
// test step's config with this. Left empty on purpose: the provider reads
// GRAYLOG_ENDPOINT/GRAYLOG_TOKEN from the environment itself (see
// provider.go's Configure), so acceptance tests never need to inline
// secrets into HCL.
func testAccProviderConfig() string {
	return `
provider "graylog" {}
`
}

// testAccClient builds a Graylog API client directly, bypassing Terraform
// entirely — used by each resource test's CheckDestroy function to verify
// the object is actually gone from the API, not just absent from state.
// Token auth only, matching testAccPreCheck's requirements; if these tests
// ever gain a basic-auth path, this needs updating too.
func testAccClient() *client.GraylogClient {
	return client.NewGraylogClientWithToken(os.Getenv("GRAYLOG_ENDPOINT"), os.Getenv("GRAYLOG_TOKEN"))
}
