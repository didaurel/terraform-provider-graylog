# Sidecar settings (System > Configurations > Sidecar). Only the properties
# set here are managed; the others keep their values. Periods are ISO 8601.
resource "graylog_cluster_config" "sidecar" {
  class = "org.graylog.plugins.sidecar.system.SidecarConfiguration"
  config = jsonencode({
    sidecar_expiration_threshold = "P14D"
    sidecar_inactive_threshold   = "PT1M"
    sidecar_update_interval      = "PT30S"
  })
}

# Limit the time range searches can cover to 30 days. Destroying this
# resource deletes the entry: Graylog goes back to its defaults for every
# search setting.
resource "graylog_cluster_config" "searches" {
  class            = "org.graylog2.indexer.searches.SearchesClusterConfig"
  reset_on_destroy = true
  config = jsonencode({
    query_time_range_limit = "P30D"
  })
}
