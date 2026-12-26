resource "graylog_event_notification" "webhook" {
  title = "On-call webhook"
  type  = "http-notification-v1"

  # Config keys are entirely specific to the notification type — see
  # Graylog's event notification documentation for the type you're using.
  # This provider's known secret fields: http-notification-v1
  # (basic_auth, api_secret) and email-notification-v1 (none).
  configuration = jsonencode({
    url                   = "https://example.com/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })
}

# A notification type with a secret/encrypted configuration field (HTTP
# basic auth, an API secret, ...) splits that field out into
# secret_configuration instead of configuration.
#
# Unlike graylog_input's secret_configuration, this MUST be resent on
# every apply as long as it should stay set — Graylog clears an omitted
# secret field here instead of preserving it, so bumping
# secret_configuration_version is only needed to force an update when nothing
# else in the resource changed.
resource "graylog_event_notification" "webhook_with_auth" {
  title = "On-call webhook (authenticated)"
  type  = "http-notification-v1"

  configuration = jsonencode({
    url                   = "https://example.com/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })

  secret_configuration = jsonencode({
    basic_auth = "${var.webhook_username}:${var.webhook_password}"
  })
  secret_configuration_version = "1"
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
# anywhere), so no secret_configuration is needed. Any field Graylog's own
# "Unable to map property" error confirmed to exist for this type
# (sender, subject, cc_emails, bcc_emails, body_template, ...) can be
# set here — this provider filters the response against whatever keys
# your own config actually sets, so it never pads state with fields
# you didn't write.
resource "graylog_event_notification" "email" {
  title = "On-call email"
  type  = "email-notification-v1"

  configuration = jsonencode({
    email_recipients = ["oncall@example.com"]
    # $${...} escapes a literal "${...}" so Terraform doesn't try to
    # interpolate it — this placeholder is Graylog's own template
    # syntax, filled in when the email is actually sent.
    subject = "[Graylog] $${event_definition_title}"
    sender  = "graylog@example.com"
  })
}
