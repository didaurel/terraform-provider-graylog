# Exemple d'utilisation du provider Graylog
#
# Pour tester localement:
# 1. Compiler le provider: make build
# 2. Installer le provider: make install
# 3. Initialiser Terraform: terraform init
# 4. Appliquer: terraform apply

terraform {
  required_providers {
    graylog = {
      # Source locale pour le développement
      source = "registry.terraform.io/local/graylog"
    }
  }
}

# Configuration du provider
# Option 1: Authentification Basic (username/password)
# provider "graylog" {
#   endpoint = "https://graylog.example.com/api"
#   username = "admin"
#   password = var.graylog_password
# }

# Option 2: Authentification par Token
provider "graylog" {
  endpoint  = var.graylog_endpoint
  auth_type = var.graylog_auth_type  # "basic" ou "token"

  # Pour auth Basic
  username = var.graylog_username
  password = var.graylog_password

  # Pour auth Token
  token = var.graylog_token

  # Headers personnalisés (optionnel)
  headers = var.graylog_headers
}

# Variables de configuration
variable "graylog_endpoint" {
  type        = string
  description = "URL de l'API Graylog (ex: https://graylog.example.com/api)"
}

variable "graylog_auth_type" {
  type        = string
  default     = "basic"
  description = "Type d'authentification: 'basic' ou 'token'"
}

variable "graylog_username" {
  type        = string
  default     = ""
  description = "Nom d'utilisateur pour l'authentification Basic"
}

variable "graylog_password" {
  type        = string
  sensitive   = true
  default     = ""
  description = "Mot de passe pour l'authentification Basic"
}

variable "graylog_token" {
  type        = string
  sensitive   = true
  default     = ""
  description = "Token pour l'authentification par token"
}

variable "graylog_headers" {
  type        = map(string)
  default     = {}
  description = "Headers personnalisés à ajouter aux requêtes"
}

# Création d'un rôle
resource "graylog_role" "developers" {
  name        = "Developers"
  description = "Rôle pour les développeurs - accès en lecture aux streams"

  permissions = [
    "streams:read:*",
    "dashboards:read:*",
    "searches:relative",
    "searches:absolute",
  ]
}

# Autre exemple de rôle
resource "graylog_role" "operators" {
  name        = "Operators"
  description = "Rôle pour les opérateurs - accès étendu"

  permissions = [
    "streams:read:*",
    "streams:edit:*",
    "dashboards:*",
    "searches:*",
    "inputs:read",
  ]
}

# ============================================
# Data Source - Lire un rôle existant
# ============================================

# Récupère les infos du rôle Admin (built-in Graylog)
data "graylog_role" "admin" {
  name = "Admin"
}

# ============================================
# Outputs
# ============================================

output "developer_role" {
  value = graylog_role.developers.name
}

# Affiche les permissions du rôle Admin
output "admin_permissions" {
  value = data.graylog_role.admin.permissions
}
