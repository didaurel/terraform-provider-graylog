terraform {
  required_providers {
    graylog = {
      source = "didaurel/graylog"
    }
  }
}

provider "graylog" {
  endpoint  = "https://graylog.example.com/api"
  auth_type = "token"
  token     = var.graylog_token

  # Optional: trust an internal CA (PEM content) and adjust the
  # per-request timeout (seconds, default 30)
  # ca_certificate = file("internal-ca.pem")
  # timeout        = 60
}

variable "graylog_token" {
  type      = string
  sensitive = true
}
