data "graylog_index_set_template" "thirty_days" {
  title = "30 days"
}

# Make it the template the web interface pre-fills.
resource "graylog_index_set_default_template" "default" {
  template_id = data.graylog_index_set_template.thirty_days.id
}
