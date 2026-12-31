data "graylog_sidecar_configuration" "filebeat" {
  name = "filebeat-linux"
}

output "filebeat_template" {
  value = data.graylog_sidecar_configuration.filebeat.template
}
