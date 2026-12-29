# A custom collector. For the ones Graylog ships (filebeat, winlogbeat,
# nxlog...), use the graylog_sidecar_collector data source instead.
resource "graylog_sidecar_collector" "vector" {
  name                  = "vector"
  node_operating_system = "linux"
  executable_path       = "/usr/bin/vector"

  # %s is replaced by the path of the configuration file the sidecar renders.
  execute_parameters    = "--config %s"
  validation_parameters = "validate %s"

  default_template = <<-EOT
    sources:
      syslog:
        type: file
        include: ["/var/log/syslog"]
  EOT
}
