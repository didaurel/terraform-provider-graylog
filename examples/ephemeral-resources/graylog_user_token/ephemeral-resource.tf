data "graylog_user" "automation" {
  username = "automation"
}

# Generated when Terraform needs it, revoked at the end of the plan or
# apply, never stored in the plan or the state. Expires after token_ttl
# (default PT1H) if Terraform can't revoke it.
ephemeral "graylog_user_token" "run" {
  user_id = data.graylog_user.automation.id
  name    = "terraform-run"
}

# For example, a second provider configuration acting as that user for
# this run only.
provider "graylog" {
  alias = "automation"
  token = ephemeral.graylog_user_token.run.token
}
