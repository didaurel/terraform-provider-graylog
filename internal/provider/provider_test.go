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

// testAccProviderConfig generates the "provider" HCL block from
// environment variables — prefix every test step's config with this.
func testAccProviderConfig() string {
	return `
provider "graylog" {
  endpoint  = "` + os.Getenv("GRAYLOG_ENDPOINT") + `"
  auth_type = "token"
  token     = "` + os.Getenv("GRAYLOG_TOKEN") + `"
}
`
}
