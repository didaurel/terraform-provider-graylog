# The easiest way to write search and state is to build the dashboard in the
# web interface, import it, and copy them from `terraform state show`.
# The IDs inside (queries, widgets, search types) are any unique strings.
locals {
  query_id       = "6c5a8e3e-4f8a-4b8e-9d55-0a1d4c1e7a01"
  widget_id      = "0b1f6c2d-8e4a-4c0b-b7f3-5d2a9e6c4b02"
  search_type_id = "9e2d7a4c-1b3f-4e6a-8c5d-7f0a2b4e6c03"
}

resource "graylog_dashboard" "errors" {
  title   = "Errors"
  summary = "Error messages of the last hour"

  # What the widgets compute: one query, with one search type per widget.
  search = jsonencode({
    queries = [{
      id        = local.query_id
      query     = { type = "elasticsearch", query_string = "level:<=3" }
      timerange = { type = "relative", range = 3600 }
      search_types = [{
        id     = local.search_type_id
        type   = "messages"
        limit  = 150
        offset = 0
      }]
    }]
  })

  # How they're displayed, per query: widgets, their titles and positions,
  # and which search types each widget displays.
  state = jsonencode({
    (local.query_id) = {
      titles = { widget = { (local.widget_id) = "Error messages" } }
      widgets = [{
        id   = local.widget_id
        type = "messages"
        config = {
          fields           = ["timestamp", "source", "message"]
          show_message_row = true
          show_summary     = false
        }
      }]
      widget_mapping = { (local.widget_id) = [local.search_type_id] }
      positions = {
        (local.widget_id) = { col = 1, row = 1, height = 4, width = 12 }
      }
    }
  })
}

# Let everyone view it.
resource "graylog_entity_share" "errors" {
  entity_grn = "grn::::dashboard:${graylog_dashboard.errors.id}"
  grantee_capabilities = {
    "grn::::builtin-team:everyone" = "view"
  }
}
