resource "graylog_input" "gelf_http" {
  title = "GELF HTTP"
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  # Configuration keys are entirely specific to the input type — see
  # Graylog's input documentation for the type you're using.
  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = 12201
    recv_buffer_size = 262144
  })
}
