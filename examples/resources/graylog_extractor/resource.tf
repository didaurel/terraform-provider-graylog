resource "graylog_extractor" "request_id" {
  input_id = graylog_input.gelf_http.id

  title           = "Extract request ID"
  type            = "regex"
  cursor_strategy = "copy"
  source_field    = "message"
  target_field    = "request_id"

  # Keys are entirely specific to the extractor type — this is "regex"'s
  # own shape.
  extractor_config = jsonencode({
    regex_value = "request_id=(\\w+)"
  })

  condition_type = "none"
}
