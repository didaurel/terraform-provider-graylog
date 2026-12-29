# There's one default template per cluster: the import ID is always "default".
# An imported resource doesn't know the previous default, so destroying it
# leaves the current default in place.
terraform import graylog_index_set_default_template.this default
