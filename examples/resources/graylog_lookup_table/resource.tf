resource "graylog_lookup_table" "example" {
  title       = "Example lookup table"
  description = "Looks up values from example_csv_adapter, cached via example_cache"
  name        = "example_lookup_table"

  cache_id        = graylog_lookup_cache.example.id
  data_adapter_id = graylog_lookup_data_adapter.example.id

  default_single_value      = ""
  default_single_value_type = "NULL"
  default_multi_value       = ""
  default_multi_value_type  = "NULL"
}
