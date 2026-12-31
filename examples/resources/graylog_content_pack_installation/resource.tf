resource "graylog_content_pack" "beats" {
  content = file("${path.module}/content-packs/beats.json")
}

# Referencing pack_id and rev makes a new rev reinstall, and makes
# Terraform uninstall before deleting the old revision.
resource "graylog_content_pack_installation" "beats" {
  pack_id = graylog_content_pack.beats.pack_id
  rev     = graylog_content_pack.beats.rev

  # Values for the parameters the pack declares, as strings. Parameters
  # left out get their declared default.
  parameters = {
    beats_port = "5044"
  }
  comment = "Managed by Terraform"
}
