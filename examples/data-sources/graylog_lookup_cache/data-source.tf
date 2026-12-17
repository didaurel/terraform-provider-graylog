data "graylog_lookup_cache" "example" {
  title = "My cache"
}

output "example_cache_name" {
  value = data.graylog_lookup_cache.example.name
}
