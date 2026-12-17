data "graylog_lookup_data_adapter" "example" {
  title = "My adapter"
}

output "example_adapter_name" {
  value = data.graylog_lookup_data_adapter.example.name
}
