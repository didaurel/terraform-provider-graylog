resource "graylog_event_notification" "webhook" {
  title = "On-call webhook"
  type  = "http-notification-v1"

  # Config keys are entirely specific to the notification type — see
  # Graylog's event notification documentation for the type you're using.
  # Only http-notification-v1's secret fields are currently known to this
  # provider (see NotificationSecretKeys in internal/client/notifications.go).
  config = jsonencode({
    url                   = "https://example.com/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })
}

# A notification type with a secret/encrypted configuration field (HTTP
# basic auth, an API secret, ...) splits that field out into
# secret_config instead of config.
#
# Unlike graylog_input's secret_configuration, this MUST be resent on
# every apply as long as it should stay set — Graylog clears an omitted
# secret field here instead of preserving it, so bumping
# secret_config_version is only needed to force an update when nothing
# else in the resource changed.
resource "graylog_event_notification" "webhook_with_auth" {
  title = "On-call webhook (authenticated)"
  type  = "http-notification-v1"

  config = jsonencode({
    url                   = "https://example.com/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })

  secret_config = jsonencode({
    basic_auth = "${var.webhook_username}:${var.webhook_password}"
  })
  secret_config_version = "1"
}

variable "webhook_username" {
  type = string
}

variable "webhook_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

# email-notification-v1 has no secret config fields (confirmed
# empirically — its full response has no {"is_set": ...}-shaped field
# anywhere), so no secret_config is needed. Only "email_recipients" is
# currently known to this provider (see NotificationConfigKeys in
# internal/client/notifications.go) — Graylog's config for this type
# has many more fields (sender, subject, cc/bcc, templates, ...) that
# haven't been verified against this provider yet.
resource "graylog_event_notification" "email" {
  title = "On-call email"
  type  = "email-notification-v1"

  config = jsonencode({
    email_recipients = ["oncall@example.com"]
  })
}
