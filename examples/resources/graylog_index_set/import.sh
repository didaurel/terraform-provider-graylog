# Index sets are imported using their server-assigned ID, not their title
# (find it via `data "graylog_index_set"` or the Graylog UI/API)
terraform import graylog_index_set.audit_logs 5f3759df1234567890abcdef
