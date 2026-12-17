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

  # Added to every message ingested by this input. Defaults to {}.
  static_fields = {
    environment = "production"
    team        = "sre"
  }
}

# An input type with a secret/encrypted configuration field (TLS key
# password, AWS secret key, ...) splits that field out into
# secret_configuration instead of configuration. Check
# /system/inputs/types/{type} for which keys are "is_encrypted": true.
resource "graylog_input" "gelf_tcp_tls" {
  title = "GELF TCP (TLS)"
  type  = "org.graylog2.inputs.gelf.tcp.GELFTCPInput"

  configuration = jsonencode({
    bind_address  = "0.0.0.0"
    port          = 12202
    tls_enable    = true
    tls_cert_file = "/etc/graylog/cert.pem"
    tls_key_file  = "/etc/graylog/key.pem"
  })

  # WriteOnly: never stored in plan or state. Bump
  # secret_configuration_version whenever this should change.
  secret_configuration = jsonencode({
    tls_key_password = var.tls_key_password
  })
  secret_configuration_version = "1"
}

variable "tls_key_password" {
  type      = string
  sensitive = true
  ephemeral = true
}
