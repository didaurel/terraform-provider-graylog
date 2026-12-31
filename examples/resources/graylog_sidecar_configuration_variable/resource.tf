resource "graylog_sidecar_configuration_variable" "log_dir" {
  name        = "log_dir"
  description = "Directory the application writes its logs to"
  content     = "/var/log/myapp"
}

# Use the reference attribute (${user.log_dir}) in configuration templates:
# Terraform then creates the variable first and deletes it last.

# For a secret, content_wo keeps the value out of the plan and the state
# (Terraform/OpenTofu >= 1.11). Change content_wo_version to apply a new value.
variable "elasticsearch_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "graylog_sidecar_configuration_variable" "es_password" {
  name               = "es_password"
  content_wo         = var.elasticsearch_password
  content_wo_version = "1"
}
