resource "graylog_sidecar_configuration_variable" "log_dir" {
  name        = "log_dir"
  description = "Directory the application writes its logs to"
  content     = "/var/log/myapp"
}

# Use the reference attribute (${user.log_dir}) in configuration templates:
# Terraform then creates the variable first and deletes it last.
