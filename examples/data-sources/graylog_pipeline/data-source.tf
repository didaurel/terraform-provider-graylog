data "graylog_pipeline" "example" {
  title = "my_pipeline"
}

output "example_pipeline_source" {
  value = data.graylog_pipeline.example.source
}
