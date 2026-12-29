data "graylog_sidecar_collector" "filebeat" {
  name                  = "filebeat"
  node_operating_system = "linux"
}

resource "graylog_sidecar_configuration_variable" "log_dir" {
  name    = "log_dir"
  content = "/var/log/myapp"
}

resource "graylog_sidecar_configuration" "myapp" {
  name         = "myapp-filebeat"
  collector_id = data.graylog_sidecar_collector.filebeat.id
  color        = "#2e7d32"

  # Sidecars whose tags match are assigned this configuration.
  tags = ["myapp"]

  # Sidecar variables such as ${sidecar.nodeName} must be escaped as $${...}
  # so that Terraform doesn't interpolate them.
  template = <<-EOT
    fields_under_root: true
    fields.collector_node_id: $${sidecar.nodeName}
    fields.gl2_source_collector: $${sidecar.nodeId}

    filebeat.inputs:
      - type: filestream
        id: myapp
        paths:
          - ${graylog_sidecar_configuration_variable.log_dir.reference}/*.log

    output.logstash:
      hosts: ["graylog.example.com:5044"]
  EOT
}
