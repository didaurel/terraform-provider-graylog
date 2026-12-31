data "graylog_sidecar_collector" "filebeat" {
  name                  = "filebeat"
  node_operating_system = "linux"
}

resource "graylog_sidecar_configuration" "nginx" {
  name         = "filebeat-nginx"
  collector_id = data.graylog_sidecar_collector.filebeat.id
  color        = "#00ff00"
  template     = <<-EOT
    filebeat.inputs:
      - type: filestream
        id: nginx
        paths:
          - /var/log/nginx/*.log
  EOT
}

# For a sidecar tags don't select: assign the configuration to it alone.
data "graylog_sidecar" "web1" {
  node_name = "web-1"
}

resource "graylog_sidecar_configuration_assignment" "web1_nginx" {
  node_id          = data.graylog_sidecar.web1.node_id
  configuration_id = graylog_sidecar_configuration.nginx.id
}
