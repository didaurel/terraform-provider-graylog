data "graylog_entity_share" "example" {
  entity_grn = "grn::::stream:${graylog_stream.example.id}"
}

output "example_grantee_capabilities" {
  value = data.graylog_entity_share.example.grantee_capabilities
}
