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

# Secret keys (private keys, passwords, credentials) go in
# secret_configuration: sent to Graylog, never stored in plan or state
# (requires Terraform/OpenTofu >= 1.11). Bump secret_configuration_version
# to re-apply a changed secret. Field names depend on the output type.
resource "graylog_output" "mtls" {
  title = "Example mTLS TCP forwarder"
  type  = "org.graylog.enterprise.integrations.outputs.journaled.TCPOutput"

  configuration = jsonencode({
    tcp_output_server = "relay.example.com"
    tcp_output_port   = 5555
    tls_enabled       = true
    mtls_enabled      = true
    mtls_client_cert  = file("client.crt")
  })

  secret_configuration = jsonencode({
    mtls_client_key = file("client.key")
  })
  secret_configuration_version = "1"
}
