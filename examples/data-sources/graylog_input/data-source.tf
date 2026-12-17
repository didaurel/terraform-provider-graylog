data "graylog_input" "gelf" {
  title = "GELF HTTP"
}

# or, if you have more than one input sharing that title:
# data "graylog_input" "gelf" {
#   id = "..."
# }

output "gelf_input_type" {
  value = data.graylog_input.gelf.type
}
