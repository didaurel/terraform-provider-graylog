data "graylog_grok_pattern" "example" {
  name = "MY_PATTERN"
}

output "example_pattern" {
  value = data.graylog_grok_pattern.example.pattern
}
