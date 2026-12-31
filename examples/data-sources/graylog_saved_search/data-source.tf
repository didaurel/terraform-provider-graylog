# Titles aren't unique in Graylog: if several saved searches share one,
# use id.
data "graylog_saved_search" "errors" {
  title = "Errors of the last hour"
}

# or: data "graylog_saved_search" "example" { id = "..." }
