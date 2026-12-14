resource "graylog_lookup_data_adapter" "example" {
  title       = "Example CSV adapter"
  description = "Looks up values from a CSV file"
  name        = "example_csv_adapter"

  config = jsonencode({
    type             = "csvfile"
    path             = "/etc/graylog/lookup-table.csv"
    separator        = ","
    quotechar        = "\""
    key_column       = "key"
    value_column     = "value"
    check_interval   = 60
    case_insensitive_lookup = false
    multi_value_lookup      = false
    cidr_lookup             = false
  })
}
