data "graylog_pipeline_rule" "example" {
  title = "my_rule"
}

output "example_rule_source" {
  value = data.graylog_pipeline_rule.example.source
}
