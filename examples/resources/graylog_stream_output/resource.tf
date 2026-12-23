resource "graylog_index_set" "example" {
  title       = "Example index set"
  description = "Index set used by the example stream"

  index_prefix   = "example-index"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20
}

resource "graylog_stream" "example" {
  title         = "example_stream"
  index_set_id  = graylog_index_set.example.id
  matching_type = "AND"

  remove_matches_from_default_stream = false
}

resource "graylog_output" "example" {
  title = "Example GELF forwarder"
  type  = "org.graylog2.outputs.GelfOutput"

  configuration = jsonencode({
    hostname = "gelf-relay.example.com"
    port     = 12201
    protocol = "UDP"
  })
}

# Forward every message routed into the stream to the output
resource "graylog_stream_output" "example" {
  stream_id = graylog_stream.example.id
  output_id = graylog_output.example.id
}
