# A content pack downloaded from Graylog's web interface (System >
# Content Packs), kept next to the configuration. To change it, edit the
# file and increase its "rev": Graylog can't change a revision.
resource "graylog_content_pack" "beats" {
  content = file("${path.module}/content-packs/beats.json")
}
