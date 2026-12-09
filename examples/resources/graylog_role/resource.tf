resource "graylog_role" "developers" {
  name        = "developers"
  description = "Read access to streams and dashboards"

  permissions = [
    "streams:read:*",
    "dashboards:read:*",
    "searches:relative",
    "searches:absolute",
  ]
}
