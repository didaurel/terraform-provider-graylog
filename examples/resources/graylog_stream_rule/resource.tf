resource "graylog_stream_rule" "audit_facility" {
  stream_id = graylog_stream.audit_logs.id

  field       = "facility"
  type        = 1 # exact match
  value       = "audit"
  inverted    = false
  description = "Only messages with facility=audit go to this stream"
}
