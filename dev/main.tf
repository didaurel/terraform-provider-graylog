# Example usage of the Graylog provider
#
# To test locally:
# 1. Build the provider: make build
# 2. Install the provider: make install
# 3. Initialize Terraform: terraform init
# 4. Apply: terraform apply

terraform {
  required_providers {
    graylog = {
      # Local source for development
      source = "registry.terraform.io/local/graylog"
    }
  }
}

# Provider configuration
# Option 1: Basic authentication (username/password)
# provider "graylog" {
#   endpoint = "https://graylog.example.com/api"
#   username = "admin"
#   password = var.graylog_password
# }

# Option 2: Token authentication
provider "graylog" {
  endpoint  = var.graylog_endpoint
  auth_type = var.graylog_auth_type  # "basic" or "token"

  # For Basic auth
  username = var.graylog_username
  password = var.graylog_password

  # For Token auth
  token = var.graylog_token

  # Custom headers (optional)
  headers = var.graylog_headers
}

# Configuration variables
variable "graylog_endpoint" {
  type        = string
  description = "Graylog API URL (e.g. https://graylog.example.com/api)"
}

variable "graylog_auth_type" {
  type        = string
  default     = "basic"
  description = "Authentication type: 'basic' or 'token'"
}

variable "graylog_username" {
  type        = string
  default     = ""
  description = "Username for Basic authentication"
}

variable "graylog_password" {
  type        = string
  sensitive   = true
  default     = ""
  description = "Password for Basic authentication"
}

variable "graylog_token" {
  type        = string
  sensitive   = true
  default     = ""
  description = "Token for token authentication"
}

variable "graylog_headers" {
  type        = map(string)
  default     = {}
  description = "Custom headers added to the requests"
}

# Create a role
resource "graylog_role" "developers" {
  name        = "Developers"
  description = "Role for developers - read access to streams"

  permissions = [
    "streams:read:*",
    "dashboards:read:*",
    "searches:relative",
    "searches:absolute",
  ]
}

# Another role example
resource "graylog_role" "operators" {
  name        = "Operators"
  description = "Role for operators - extended access"

  permissions = [
    "streams:read:*",
    "streams:edit:*",
    "dashboards:*",
    "searches:*",
    "inputs:read",
  ]
}

# ============================================
# Data Source - Read an existing role
# ============================================

# Fetch the Admin role's info (built into Graylog)
data "graylog_role" "admin" {
  name = "Admin"
}

# ============================================
# Outputs
# ============================================

output "developer_role" {
  value = graylog_role.developers.name
}

# Display the Admin role's permissions
output "admin_permissions" {
  value = data.graylog_role.admin.permissions
}
