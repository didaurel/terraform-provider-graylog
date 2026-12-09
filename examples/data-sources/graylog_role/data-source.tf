data "graylog_role" "admin" {
  name = "Admin"
}

output "admin_permissions" {
  value = data.graylog_role.admin.permissions
}
