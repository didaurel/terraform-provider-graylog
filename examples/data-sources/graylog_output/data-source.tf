data "graylog_output" "relay" {
  title = "Syslog relay"
}

output "relay_output_type" {
  value = data.graylog_output.relay.type
}
