# Only one authentication backend can be active on a Graylog cluster at a
# time; this resource does not manage which backend is active (see
# GET/PUT /system/authentication/services/backends/active-backend on your
# instance for that).
#
# system_user_password_wo is write-only (never stored in plan or state —
# use an ephemeral resource or a sensitive variable for the real value)
# and Graylog CLEARS it if it's ever omitted from an apply, so it must
# stay set on every apply, not just the first one; bump
# system_user_password_wo_version whenever the password itself changes.
resource "graylog_ldap_authentication_backend" "example" {
  title       = "Corporate LDAP"
  description = "Managed by Terraform"

  servers = [
    {
      host = "ldap.example.com"
      port = 389
    }
  ]

  transport_security  = "start_tls"
  verify_certificates = true
  system_user_dn      = "cn=graylog,ou=services,dc=example,dc=com"

  system_user_password_wo         = var.ldap_bind_password
  system_user_password_wo_version = "1"

  user_search_base         = "ou=users,dc=example,dc=com"
  user_search_pattern      = "(uid={0})"
  user_name_attribute      = "uid"
  user_full_name_attribute = "cn"

  # Role IDs, not names: Graylog accepts a name but it grants nothing.
  # curl -u admin https://graylog.example.com/api/authz/roles | jq '.roles[] | {name, id}'
  default_roles = [var.reader_role_id]
}

variable "reader_role_id" {
  type        = string
  description = "ID of Graylog's built-in Reader role"
}
