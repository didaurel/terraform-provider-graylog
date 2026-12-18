data "graylog_event_definition" "example" {
  title = "High CPU usage"
}

output "example_event_definition_state" {
  value = data.graylog_event_definition.example.state
}
