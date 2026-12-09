data "graylog_stream" "default" {
  title = "Default Stream"
}

output "default_stream_index_set_id" {
  value = data.graylog_stream.default.index_set_id
}
