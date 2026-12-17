# There is no way to attach this output to a stream through Graylog's REST
# API (confirmed empirically — not supported in this provider's target
# version). This output exists standalone once created.
resource "graylog_output" "example" {
  title = "Example GELF forwarder"
  type  = "org.graylog2.outputs.GelfOutput"

  configuration = jsonencode({
    hostname = "gelf-relay.example.com"
    port     = 12201
    protocol = "UDP"
  })
}
