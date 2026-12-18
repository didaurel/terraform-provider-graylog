data "graylog_extractor" "example" {
  input_id = graylog_input.example.id
  title    = "Extract severity"
}

output "example_extractor_source_field" {
  value = data.graylog_extractor.example.source_field
}
