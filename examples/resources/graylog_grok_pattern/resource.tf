resource "graylog_grok_pattern" "app_id" {
  name    = "APP_ID"
  pattern = "app-[0-9]{4}"
}
