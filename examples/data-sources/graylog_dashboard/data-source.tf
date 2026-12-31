# Titles aren't unique in Graylog: if several dashboards share one, use id.
data "graylog_dashboard" "operations" {
  title = "Operations"
}

# Share a dashboard built in the web interface with everyone.
resource "graylog_entity_share" "operations" {
  entity_grn = "grn::::dashboard:${data.graylog_dashboard.operations.id}"
  grantee_capabilities = {
    "grn::::builtin-team:everyone" = "view"
  }
}
