# Offered by the web interface when creating an index set. Takes the same
# rotation/retention and data_tiering attributes as graylog_index_set.
resource "graylog_index_set_template" "short_lived" {
  title       = "Short-lived (7 days)"
  description = "For debug and high-volume, low-value logs"

  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  data_tiering = {
    index_lifetime_min = "P5D"
    index_lifetime_max = "P7D"
  }
}

resource "graylog_index_set_template" "daily_90" {
  title = "Daily rotation, 90 days"

  shards         = 2
  replicas       = 1
  index_analyzer = "standard"

  rotation_strategy     = "time"
  rotation_period       = "P1D"
  max_number_of_indices = 90
}
