# The collectors Graylog ships exist once per operating system.
data "graylog_sidecar_collector" "filebeat" {
  name                  = "filebeat"
  node_operating_system = "linux"
}

# or: data "graylog_sidecar_collector" "example" { id = "..." }
