# The sidecar must have registered with Graylog. Node names are usually
# host names; if several sidecars share one, use node_id.
data "graylog_sidecar" "web1" {
  node_name = "web-1"
}
