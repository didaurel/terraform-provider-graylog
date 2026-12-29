resource "graylog_index_set_template" "standard" {
  title          = "Standard (30-40 days)"
  shards         = 1
  replicas       = 1
  index_analyzer = "standard"

  data_tiering = {
    index_lifetime_min = "P30D"
    index_lifetime_max = "P40D"
  }
}

# One per cluster. On destroy, the template that was the default before
# is made the default again, which lets the template above be destroyed
# too (Graylog refuses to delete the default template).
resource "graylog_index_set_default_template" "this" {
  template_id = graylog_index_set_template.standard.id
}
