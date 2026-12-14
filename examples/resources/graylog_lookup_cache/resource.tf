resource "graylog_lookup_cache" "example" {
  title       = "Example cache"
  description = "Caches lookups for 60 seconds"
  name        = "example_cache"

  config = jsonencode({
    type                     = "guava_cache"
    max_size                 = 1000
    expire_after_access      = 60
    expire_after_access_unit = "SECONDS"
    expire_after_write       = 0
    expire_after_write_unit  = null
    ignore_null              = null
    ttl_empty                = null
    ttl_empty_unit           = null
  })
}
