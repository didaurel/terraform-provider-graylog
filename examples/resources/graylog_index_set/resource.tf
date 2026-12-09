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

  # Also deletes the underlying indices (not just the index set config) on
  # `terraform destroy` or a forced replacement. Defaults to false.
  delete_indices_on_destroy = true
}
