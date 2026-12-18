data "graylog_pipeline_connection" "example" {
  stream_id = graylog_stream.example.id
}

output "example_connected_pipeline_ids" {
  value = data.graylog_pipeline_connection.example.pipeline_ids
}
