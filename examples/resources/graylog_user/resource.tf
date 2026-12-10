resource "graylog_user" "jdoe" {
  username   = "jdoe"
  email      = "jdoe@example.com"
  first_name = "Jane"
  last_name  = "Doe"

  # WriteOnly: never stored in plan or state (requires Terraform/OpenTofu
  # >= 1.11). Bump password_wo_version whenever the password should change.
  password_wo         = var.jdoe_password
  password_wo_version = "1"

  roles = ["Reader"]
}

variable "jdoe_password" {
  type      = string
  sensitive = true
  ephemeral = true
}
