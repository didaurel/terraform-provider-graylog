data "graylog_index_set" "default" {
  title = "Default index set"
}

output "default_index_prefix" {
  value = data.graylog_index_set.default.index_prefix
}
