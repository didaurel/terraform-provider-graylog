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
# A real threshold alert: fire when more than 100 matching messages
# occur within the search window. "series" names a metric (valid "type"
# values come from GET /events/entity_types's "aggregation_functions":
# avg, card, count, max, min, stddev, sum, sumofsquares, variance,
# percentage, percentile, latest — "field" is required for all but
# "count"), and "conditions" is a comparison expression referencing that
# series by its "id" via "number-ref". Only the ">" operator with a
# "number-ref"/"number" pair has been verified against this provider's
# Graylog instance; other operators (<, >=, <=, ==) and boolean
# combinators (&&, ||) are presumed symmetric but unconfirmed, so check
# your own instance via curl before relying on them.
resource "graylog_event_definition" "example" {
  title    = "Example event definition"
  priority = 2 # 1 (low) to 3 (high)
  state    = "ENABLED"
  type     = "aggregation-v1"

  config = jsonencode({
    query    = "level:ERROR"
    streams  = [] # empty = search across all streams
    group_by = []
    series = [
      {
        type  = "count"
        id    = "error-count"
        field = null
      }
    ]
    conditions = {
      expression = {
        expr = ">"
        left = {
          expr = "number-ref"
          ref  = "error-count"
        }
        right = {
          expr  = "number"
          value = 100
        }
      }
    }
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
