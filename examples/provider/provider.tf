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
}

variable "graylog_token" {
  type      = string
  sensitive = true
}
