resource "graylog_user" "cronjob" {
  username   = "cronjob-bot"
  email      = "cronjob-bot@example.com"
  first_name = "Cronjob"
  last_name  = "Bot"

  password_wo         = "a-strong-generated-password"
  password_wo_version = "1"

  roles = ["Reader"]
}

resource "graylog_user_token" "cronjob" {
  user_id   = graylog_user.cronjob.id
  name      = "cronjob"
  token_ttl = "P90D" # defaults to Graylog's own default (30 days) if omitted

  # Graylog has no renew/rotate endpoint: bump any value here to force
  # this token to be revoked and a new one generated in its place.
  keepers = {
    rotation = "2026-12"
  }
}

output "cronjob_token" {
  value     = graylog_user_token.cronjob.token
  sensitive = true
}
