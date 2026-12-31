# Installations are imported using <pack_id>/<installation_id>; the IDs
# are on System > Content Packs, or in GET /api/system/content_packs/<pack_id>/installations.
# parameters then holds every parameter, defaults included; the
# configuration can leave the defaults out without reinstalling.
terraform import graylog_content_pack_installation.beats 4d9d4d8f-2b9a-4d16-a3c5-3e8f7b1c2a90/5f3759df1234567890abcdef
