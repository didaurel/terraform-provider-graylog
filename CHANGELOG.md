# Changelog

## 0.1.3 (Unreleased)

NOTES:

* If you already manage a `graylog_stream` or `graylog_input` with Terraform and have since paused/stopped it outside Terraform (e.g. via the Graylog UI), your first `apply` after upgrading to this version will reactivate it: `disabled` on `graylog_stream` and `started` on `graylog_input` both default to their "active" value (`false`/`true`), matching this provider's pre-existing behavior on create, but now also enforced on every apply instead of only once.

FEATURES:

* **New Resource:** `graylog_grok_pattern`
* **New Resource:** `graylog_pipeline_rule`
* **New Resource:** `graylog_pipeline`
* **New Resource:** `graylog_pipeline_connection`
* **New Resource:** `graylog_lookup_data_adapter`
* **New Resource:** `graylog_lookup_cache`
* **New Resource:** `graylog_lookup_table`

ENHANCEMENTS:

* `graylog_stream`: `disabled` is now settable (pauses/resumes the stream), instead of always being activated on create with no way to change it afterward
* `graylog_input`: new `started` attribute (starts/stops the input) and `state` attribute (Graylog's reported run state, or "STOPPED"), using the cluster-wide `/cluster/inputstates` endpoints so it behaves correctly on a multi-node Graylog cluster

BUG FIXES:

* `graylog_pipeline_rule`, `graylog_pipeline`: `title` is now read-only (Computed), since Graylog actually derives it from the `rule "NAME"`/`pipeline "NAME"` line inside `source` and silently overwrites whatever was sent — leaving it a settable, Required attribute could make `Create` fail with "Provider produced inconsistent result after apply" the moment the two diverged
* `graylog_lookup_cache`, `graylog_lookup_data_adapter`: `config` no longer shows a permanent diff from extra keys Graylog pads a minimal config with (e.g. `guava_cache` adding back `expire_after_write_unit`, `ignore_null`, `ttl_empty`, `ttl_empty_unit`)

## 0.1.2 (December 14, 2026)

BUG FIXES:

* `provider`: `headers` now returns a clear error when one of its values is unknown at plan time (e.g. derived from a resource that hasn't been applied yet), instead of an internal map-conversion error

## 0.1.1 (December 14, 2026)

ENHANCEMENTS:

* `provider`: `headers` is now marked sensitive, since it's commonly used to carry credentials (e.g. a bypass token for an auth proxy in front of Graylog)

## 0.1.0 (December 13, 2026)

Initial release.

FEATURES:

* **New Resource:** `graylog_role`
* **New Resource:** `graylog_user`
* **New Resource:** `graylog_user_token`
* **New Resource:** `graylog_index_set`
* **New Resource:** `graylog_stream`
* **New Resource:** `graylog_stream_rule`
* **New Resource:** `graylog_input`
* **New Resource:** `graylog_extractor`
* **New Resource:** `graylog_event_notification`
* **New Resource:** `graylog_event_definition`
* **New Data Source:** `graylog_role`
* **New Data Source:** `graylog_user`
* **New Data Source:** `graylog_index_set`
* **New Data Source:** `graylog_stream`
