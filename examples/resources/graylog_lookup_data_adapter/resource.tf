# Only the keys Graylog actually requires for csvfile (confirmed via a real
# 400 "Missing required properties" error): path, separator, quotechar,
# key_column, value_column and check_interval. case_insensitive_lookup,
# multi_value_lookup and cidr_lookup are optional (Graylog-side defaults)
# and left out here on purpose — see GET /system/lookup/types/adapters on
# your instance for every type's full default_config.
resource "graylog_lookup_data_adapter" "example" {
  title       = "Example CSV adapter"
  description = "Looks up values from a CSV file"
  name        = "example_csv_adapter"

  configuration = jsonencode({
    type           = "csvfile"
    path           = "/etc/graylog/lookup-table.csv"
    separator      = ","
    quotechar      = "\""
    key_column     = "key"
    value_column   = "value"
    check_interval = 60
  })
}
