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

# Rotate daily, keep 90 indices, then close the oldest instead of deleting
# it. rotation_strategy can be "time-size-optimizing" (the default, above),
# "count" (rotation_max_docs), "size" (rotation_max_size, in bytes) or
# "time" (rotation_period, plus the optional rotation_max_period and
# rotate_empty_index_set).
resource "graylog_index_set" "firewall" {
  title          = "Firewall"
  index_prefix   = "firewall"
  shards         = 2
  replicas       = 1
  index_analyzer = "standard"

  rotation_strategy = "time"
  rotation_period   = "P1D"

  retention_strategy    = "close"
  max_number_of_indices = 90
}
