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

# Rotate daily and keep 90 indices. rotation_strategy can be
# "time-size-optimizing" (the default, above), "count" (rotation_max_docs),
# "size" (rotation_max_size, in bytes) or "time" (rotation_period, plus the
# optional rotation_max_period and rotate_empty_index_set).
#
# retention_strategy = "close" closes the oldest index instead of deleting
# it, but the graylog.conf Graylog ships disables it, along with "none"
# (disabled_retention_strategies = none,close).
resource "graylog_index_set" "firewall" {
  title          = "Firewall"
  index_prefix   = "firewall"
  shards         = 2
  replicas       = 1
  index_analyzer = "standard"

  rotation_strategy = "time"
  rotation_period   = "P1D"

  retention_strategy    = "delete"
  max_number_of_indices = 90
}

# Data tiering instead of rotation and retention strategies: Graylog
# rotates indices and deletes them once they reach index_lifetime_max.
# Leave every rotation_*, retention_strategy and max_number_of_indices
# attribute unset. Only "hot_only" is supported (the default type);
# "hot_warm" needs Graylog Enterprise.
resource "graylog_index_set" "app" {
  title          = "App"
  index_prefix   = "app"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  data_tiering = {
    index_lifetime_min = "P30D"
    index_lifetime_max = "P40D"
  }
}
