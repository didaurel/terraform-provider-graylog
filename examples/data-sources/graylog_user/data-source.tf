data "graylog_user" "admin" {
  username = "admin"
}

output "admin_roles" {
  value = data.graylog_user.admin.roles
}
