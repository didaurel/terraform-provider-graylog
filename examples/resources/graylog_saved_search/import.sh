# Saved searches are imported using their ID (in the search's URL). The
# imported search and state hold every property Graylog stores; copy them
# into the configuration, dropping the defaults you don't need.
terraform import graylog_saved_search.ssh_failures 5f3759df1234567890abcdef
