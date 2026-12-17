data "graylog_lookup_table" "example" {
  title = "My lookup table"
}

output "example_lookup_table_name" {
  value = data.graylog_lookup_table.example.name
}
