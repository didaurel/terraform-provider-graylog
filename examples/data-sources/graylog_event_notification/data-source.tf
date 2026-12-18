data "graylog_event_notification" "example" {
  title = "Ops email"
}

output "example_notification_type" {
  value = data.graylog_event_notification.example.type
}
