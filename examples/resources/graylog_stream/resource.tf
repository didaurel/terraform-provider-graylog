resource "graylog_index_set" "audit_logs" {
  title       = "Audit Logs"
  description = "Index set for audit log streams"

  index_prefix   = "audit-logs"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20
}

resource "graylog_stream" "audit_logs" {
  title       = "Audit Logs"
  description = "Routes audit log messages to their own index set"

  index_set_id                       = graylog_index_set.audit_logs.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = true
}
