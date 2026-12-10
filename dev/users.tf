# Example usage of the graylog_user resource and data source
#
# Uses the same provider configuration as main.tf (same root module).

# Create a user, assigned the roles created in main.tf
resource "graylog_user" "jdoe" {
  username   = "jdoe"
  email      = "jdoe@example.com"
  first_name = "Jane"
  last_name  = "Doe"

  password_wo         = var.jdoe_password
  password_wo_version = "1"

  roles = [
    graylog_role.developers.name,
  ]
}

variable "jdoe_password" {
  type        = string
  sensitive   = true
  ephemeral   = true
  description = "Password for the jdoe user"
}

# ============================================
# Data Source - Read an existing user
# ============================================

# Fetch the built-in admin user's info
data "graylog_user" "admin" {
  username = "admin"
}

# ============================================
# Outputs
# ============================================

output "jdoe_email" {
  value = graylog_user.jdoe.email
}

output "admin_roles" {
  value = data.graylog_user.admin.roles
}
