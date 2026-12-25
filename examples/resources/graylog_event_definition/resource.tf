resource "graylog_event_notification" "webhook" {
  title = "On-call webhook"
  type  = "http-notification-v1"

  configuration = jsonencode({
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

  configuration = jsonencode({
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

# Cron scheduling instead of a fixed interval: use_cron_scheduling takes
# a 6-field Quartz expression (seconds first — NOT standard 5-field
# cron), cron_timezone an IANA zone id. search_within_ms and
# execute_every_ms are still required even in cron mode (confirmed
# empirically). Omit use_cron_scheduling entirely for interval
# scheduling — don't set it to false explicitly, since this provider
# can't distinguish an explicit false from Graylog's own default and
# that would produce a permanent diff (see
# client.EventDefinitionConfigKeyDefault's doc comment).
resource "graylog_event_definition" "cron_example" {
  title    = "Example cron-scheduled event definition"
  priority = 2
  state    = "ENABLED"
  type     = "aggregation-v1"

  configuration = jsonencode({
    query               = ""
    streams             = []
    group_by            = []
    series              = []
    use_cron_scheduling = true
    cron_expression     = "0 */5 * * * ?" # every 5 minutes
    cron_timezone       = "UTC"
    search_within_ms    = 300000
    execute_every_ms    = 60000
    event_limit         = 100
  })

  notifications = []
}
