data "graylog_ldap_authentication_backend" "example" {
  title = "Corporate LDAP"
}

output "example_ldap_backend_search_base" {
  value = data.graylog_ldap_authentication_backend.example.user_search_base
}
