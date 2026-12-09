resource "graylog_user" "jdoe" {
  username   = "jdoe"
  email      = "jdoe@example.com"
  first_name = "Jane"
  last_name  = "Doe"
  password   = var.jdoe_password

  roles = ["Reader"]
}

variable "jdoe_password" {
  type      = string
  sensitive = true
}
