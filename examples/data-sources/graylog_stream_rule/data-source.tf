data "graylog_stream_rule" "example" {
  stream_id = graylog_stream.example.id
  id        = "..."
}

output "example_stream_rule_field" {
  value = data.graylog_stream_rule.example.field
}
