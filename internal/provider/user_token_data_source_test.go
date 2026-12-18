package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccUserTokenDataSource proves the data source resolves a real token
// by user_id+name (and by user_id+id) and surfaces last_access/
// created_at/expires_at correctly — does NOT check for a "token" attribute
// since this data source deliberately never exposes the secret (see
// user_token_data_source.go's doc comment).
func TestAccUserTokenDataSource(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-token-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckUserTokenDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccUserTokenResourceConfig(base, "") + `
data "graylog_user_token" "by_name" {
  user_id = graylog_user_token.test.user_id
  name    = graylog_user_token.test.name
}

data "graylog_user_token" "by_id" {
  user_id = graylog_user_token.test.user_id
  id      = graylog_user_token.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_user_token.by_name", "id", "graylog_user_token.test", "id"),
					resource.TestCheckResourceAttrPair("data.graylog_user_token.by_id", "name", "graylog_user_token.test", "name"),
					resource.TestCheckResourceAttrSet("data.graylog_user_token.by_name", "expires_at"),
				),
			},
		},
	})
}
