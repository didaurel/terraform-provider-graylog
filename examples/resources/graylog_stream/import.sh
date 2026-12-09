# Streams are imported using their server-assigned ID, not their title
# (find it via `data "graylog_stream"` or the Graylog UI/API)
terraform import graylog_stream.audit_logs 5f3759df1234567890abcdef
