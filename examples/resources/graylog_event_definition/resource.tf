resource "graylog_event_notification" "webhook" {
  title = "On-call webhook"
  type  = "http-notification-v1"

  config = jsonencode({
    url                   = "https://example.com/webhook"
    api_key_as_header     = false
    api_key               = ""
    skip_tls_verification = false
  })
}

# Only aggregation-v1 has been verified against a real Graylog instance
# as of this writing. Check GET /events/entity_types on your own instance
# before assuming another processor type (correlation-v1, sigma-v1, ...)
# is available or shares this same config shape.
#
# This is a minimal, empirically-verified aggregation-v1 config: an
# empty query/group_by/series matches on every run, which is enough to
# prove out the resource end-to-end (query, streams, group_by, series,
# search_within_ms, execute_every_ms, event_limit are the fields Graylog
# requires). A real threshold alert needs "series" (which metric to
# compute) and "conditions" (the threshold expression) filled in with a
# real shape — that hasn't been verified against this provider's own
# Graylog instance yet, so it's deliberately left out here rather than
# guessed. Check your Graylog instance's behavior via curl (create one
# through the Graylog UI, then GET it back) before writing that config
# by hand.
resource "graylog_event_definition" "example" {
  title    = "Example event definition"
  priority = 2 # 1 (low) to 3 (high)
  state    = "ENABLED"
  type     = "aggregation-v1"

  config = jsonencode({
    query            = ""
    streams          = [] # empty = search across all streams
    group_by         = []
    series           = []
    search_within_ms = 300000 # 5 minutes
    execute_every_ms = 60000  # check every minute
    event_limit      = 100
  })

  notifications = [
    {
      notification_id = graylog_event_notification.webhook.id
    }
  ]
}
