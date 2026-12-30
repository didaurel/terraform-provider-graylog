# Same attributes as graylog_dashboard. The easiest way to write search and
# state is to save the search in the web interface, import it, and copy
# them from `terraform state show`.
locals {
  query_id       = "3f6e1a2b-7c4d-4e5f-8a9b-0c1d2e3f4a01"
  widget_id      = "8b7a6c5d-4e3f-4a2b-9c1d-0e2f3a4b5c02"
  search_type_id = "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c03"
}

resource "graylog_saved_search" "ssh_failures" {
  title = "SSH authentication failures"

  search = jsonencode({
    queries = [{
      id        = local.query_id
      query     = { type = "elasticsearch", query_string = "application_name:sshd AND message:\"Failed password\"" }
      timerange = { type = "relative", range = 86400 }
      search_types = [{
        id     = local.search_type_id
        type   = "messages"
        limit  = 150
        offset = 0
      }]
    }]
  })

  state = jsonencode({
    (local.query_id) = {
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
        (local.widget_id) = { col = 1, row = 1, height = 6, width = 12 }
      }
    }
  })
}
