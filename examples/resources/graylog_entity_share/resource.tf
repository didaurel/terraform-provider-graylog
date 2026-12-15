# Share a stream with the built-in "everyone" team (view access) and one
# specific user (manage access). This is a full replace every apply: any
# grantee not listed here is unshared, even if it was granted outside
# Terraform.
resource "graylog_entity_share" "example" {
  entity_grn = "grn::::stream:${graylog_stream.example.id}"

  grantee_capabilities = {
    "grn::::builtin-team:everyone"           = "view"
    "grn::::user:${graylog_user.example.id}" = "manage"
  }
}
