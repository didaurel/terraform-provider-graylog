# Only one authentication backend can be active on a Graylog cluster at a
# time; this resource does not manage which backend is active (see
# GET/PUT /system/authentication/services/backends/active-backend on your
# instance for that).
resource "graylog_ldap_authentication_backend" "example" {
  title       = "Corporate LDAP"
  description = "Managed by Terraform"

  servers = [
    {
      host = "ldap.example.com"
      port = 389
    }
  ]

  transport_security   = "start_tls"
  verify_certificates  = true
  system_user_dn       = "cn=graylog,ou=services,dc=example,dc=com"
  system_user_password = var.ldap_bind_password

  user_search_base         = "ou=users,dc=example,dc=com"
  user_search_pattern      = "(uid={0})"
  user_name_attribute      = "uid"
  user_full_name_attribute = "cn"

  default_roles = ["Reader"]
}
