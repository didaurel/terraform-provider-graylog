# Only the keys Graylog actually requires for guava_cache (confirmed via a
# real 400 "Missing required properties" error): max_size,
# expire_after_access(_unit) and expire_after_write are mandatory,
# everything else (expire_after_write_unit, ignore_null, ttl_empty,
# ttl_empty_unit) is optional and left out here on purpose — Graylog pads
# those back as null in its response, which this provider filters back out
# rather than making the user write them explicitly.
resource "graylog_lookup_cache" "example" {
  title       = "Example cache"
  description = "Caches lookups for 60 seconds"
  name        = "example_cache"

  configuration = jsonencode({
    type                     = "guava_cache"
    max_size                 = 1000
    expire_after_access      = 60
    expire_after_access_unit = "SECONDS"
    expire_after_write       = 0
  })
}
