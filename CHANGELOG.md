# Changelog

## 0.6.0 (January 1, 2027)

FEATURES:

* New resource `graylog_content_pack`: uploads a content pack revision from its JSON (`content`, for example `file("pack.json")` with a pack downloaded from the web interface), and exposes `pack_id`, `rev` and `name`. Graylog can't change a revision: changing `id` or `rev` in `content` uploads a new revision and deletes the old one, and any other change without a new `rev` is refused at plan time. Graylog refuses to delete a revision that is still installed; the error then says how to proceed. Not importable.
* New resource `graylog_content_pack_installation`: installs a revision (`pack_id`, `rev`), which creates its entities, listed in `entities`. `parameters` gives the values of the parameters the pack declares, as strings converted to each parameter's type; the ones left out get their declared default. Missing, unknown and mistyped parameters are reported at plan time when the revision is already uploaded (at apply time otherwise), instead of Graylog's bare server error. Graylog can't change an installation, so changing `pack_id`, `rev`, `comment` or a parameter's value reinstalls, which recreates the entities with new IDs; the plan warns about it. Leaving out a parameter at its default, or writing the default out, changes nothing: an imported installation, whose `parameters` hold every value, can be configured with only the values that differ from the defaults. `parameters` is `sensitive`; secrets go in the write-only `parameters_wo`, with `parameters_wo_version`, and never reach the state (see the secrets guide). Planning a destroy warns about the entities uninstalling deletes. Destroying it uninstalls the revision, which deletes the entities it created, unless `uninstall_on_destroy` is false; entities Graylog fails to delete are reported in a warning. Imported with `<pack_id>/<installation_id>`.
* New resource `graylog_sidecar_configuration_assignment`: assigns a sidecar configuration to one sidecar (`node_id`, `configuration_id`), in addition to the sidecars the configuration's tags select. The sidecar must have registered with Graylog; the error says so otherwise. Graylog only replaces a sidecar's manual assignments as a whole, so the provider adds or removes its own and keeps the others, such as ones made in the web interface; resources on the same sidecar are applied one at a time within a run, but two runs changing the same sidecar at the same time (from two workspaces, for example) can overwrite each other's assignments. `assigned_from_tags` shows the sidecar tags that also assign the configuration: destroying the resource then leaves that assignment, with a warning. Imported with `<node_id>/<configuration_id>`.
* New data source `graylog_sidecar`: finds a registered sidecar by `node_name` (usually its host name) or `node_id`, with its `operating_system`, `tags`, `active`, `last_seen` and `sidecar_version`. A node name several sidecars share is reported as ambiguous.
* New data sources `graylog_dashboard` and `graylog_saved_search`: find a dashboard or saved search by `title` or `id`, for example one built in the web interface, to share it with `graylog_entity_share`. They expose `summary`, `description`, `search_id`, and `search` and `state` as JSON, Graylog's defaults included. A title several views share is reported as ambiguous; an `id` of the other view type is reported with the data source to use.
* New data source `graylog_index_set_template`: finds an index set template by `title` or `id`, with the same attributes as the resource, plus `built_in`. A title several templates share is reported as ambiguous.
* New data source `graylog_sidecar_configuration`: finds a sidecar configuration by `name` or `id`, with its `collector_id`, `color`, `template` and `tags`.

ENHANCEMENTS:

* `graylog_index_set` and `graylog_input`: new `timeouts` block (`create`, and `update` for inputs; defaults 1m for index sets, 2m for inputs). It bounds how long the provider waits for Graylog to catch up after a change: an index set becoming readable, an input settling in the requested run state. Those waits used to stop after a fixed 5 seconds (index set) or 10 seconds per wait (input), which a loaded instance could exceed; they still end as soon as Graylog has caught up. An index set still unreadable at the deadline now produces a warning instead of passing silently. Other resources don't wait for Graylog, so the provider's per-request `timeout` covers them.

BUG FIXES:

* `graylog_input`: an update could rarely leave a running input stopped, with no error and the next plan wanting to start it. Graylog restarts the input on its own for each change (the input itself, then each static field added or deleted), and the provider could check the run state between two of those restarts. Update now leaves out the request that restarts the input when only `static_fields` or `started` change, waits for a running input to show up again after its restarts, and checks again about a second after the desired state is reached. If the input still isn't in the requested state after a few attempts, a warning now says so.

## 0.5.0 (December 31, 2026)

FEATURES:

* New resource `graylog_dashboard`: `title`, `summary`, `description`, and the dashboard's `search` (queries and search types) and `state` (widgets, positions, titles, widget_mapping per query) as the JSON Graylog uses, so anything the web interface builds can be managed: build the dashboard there, import it, and copy `search` and `state` from the state. Graylog's searches can't be updated, so changing `search` creates a new one, as the web interface does (`search_id`), even if the change only leaves out defaults an imported state has: the plan then warns about it. Only the properties set are compared with Graylog's, which adds defaults. The consistency checks Graylog does between `search` and `state` (query IDs, widget_mapping, positions) are done at plan time. Share dashboards with `graylog_entity_share`.
* New resource `graylog_index_set_template`: the index set templates the web interface offers when creating an index set. It takes `shards`, `replicas`, `index_analyzer`, and the same rotation, retention and `data_tiering` attributes as `graylog_index_set`. Graylog refuses to delete the default template; the error then says how to proceed.
* New resource `graylog_index_set_default_template`: chooses the cluster's default index set template (`template_id`), one per cluster, imported with the ID `default`. Built-in templates can't be the default. Graylog can't be left without a default, so destroying the resource makes the template that was the default before it was created (`previous_template_id`) the default again, if it still exists. That lets a configuration managing both the default and its template be destroyed.
* New resource `graylog_cluster_config`: manages properties of one of Graylog's cluster configuration entries (search limits, sidecar, events, password policy...), identified by `class` and imported with the class name. `config` is a JSON object; only its top-level properties are managed: they are merged into the stored entry, since Graylog replaces the whole entry and refuses incomplete ones. When nothing is stored for the class yet, `config` must include every property Graylog has no default for; the error then says so. A warning tells when Graylog stores a value differently from `config`. A property removed from `config` is no longer managed and keeps its last value in Graylog. Two resources setting the same property of a class overwrite each other without warning. Destroying the resource leaves the entry as is, unless `reset_on_destroy` is set: the entry is then deleted, and Graylog goes back to the class's defaults for all its properties.
* New resource `graylog_message_processors`: the order in which message processors run (`processor_order`, class names) and which are disabled (`disabled_processors`), one per cluster, imported with the ID `default`. Graylog silently fixes an order that leaves out or misspells processors, so the provider checks it against the installed processors first and lists them in the error; `available_processors` maps the names the web interface shows to class names. Leaving `processor_order` unset keeps Graylog's order. Destroying the resource leaves Graylog's configuration as is.
* New resource `graylog_saved_search`: a saved search, with the same attributes and behaviour as `graylog_dashboard` (Graylog stores both as views). Importing a dashboard's ID into it, or a saved search's into `graylog_dashboard`, fails with an error naming the right resource.
* New resource `graylog_sidecar_collector`, for custom sidecar collectors: `name`, `node_operating_system`, `service_type` (`exec`, or `svc` on Windows), `executable_path`, `execute_parameters`, `validation_parameters`, `default_template`.
* New data source `graylog_sidecar_collector`: finds a collector by `name` and `node_operating_system`, or by `id`, including the ones Graylog ships (filebeat, winlogbeat, nxlog...).
* New resource `graylog_sidecar_configuration`: a collector configuration (`name`, `collector_id`, `color`, `template`), assigned to the sidecars whose tags match `tags`. Assigning configurations to individual sidecars isn't managed. Graylog refuses to delete a configuration still assigned to a sidecar; the error then says how to proceed.
* New resource `graylog_sidecar_configuration_variable`: a variable (`name`, `description`, and `content`, or write-only `content_wo` with `content_wo_version` for a secret, never stored in the state) for configuration templates. Its `reference` attribute (`${user.<name>}`) is meant to be used in templates, so that Terraform orders creation and deletion correctly. Graylog rewrites the templates that use a variable when it is renamed.

ENHANCEMENTS:

* `graylog_index_set`: every rotation and retention strategy Graylog offers can now be chosen. `rotation_strategy` is `time-size-optimizing` (the default, as before), `count` (`rotation_max_docs`), `size` (`rotation_max_size`) or `time` (`rotation_period`, `rotation_max_period`, `rotate_empty_index_set`). `retention_strategy` is `delete` (the default, as before), `close` or `none`; the graylog.conf Graylog ships disables the last two (`disabled_retention_strategies`), and Graylog's error for that only says `retentionStrategyConfig`, so the provider adds an explanation. `rotation_min_lifetime` and `rotation_max_lifetime` are now optional, since only `time-size-optimizing` uses them. Existing configurations keep working unchanged. Setting an attribute that doesn't belong to the chosen strategy, or leaving out one it requires, is reported at plan time.
* `graylog_index_set`: new `data_tiering` attribute (`type = "hot_only"`, `index_lifetime_min`, `index_lifetime_max`) to use Graylog's data tiering instead of rotation and retention strategies; `hot_warm` needs Graylog Enterprise and isn't supported. With `data_tiering` set, the `rotation_*`, `retention_strategy` and `max_number_of_indices` attributes must be left unset and read back null. `max_number_of_indices` is therefore now optional, and still required without `data_tiering`.
* `graylog_index_set` (data source): exposes the same strategy attributes, and `data_tiering`. For an index set that doesn't use `time-size-optimizing`, `rotation_min_lifetime` and `rotation_max_lifetime` are now null instead of `""`.

BUG FIXES:

* `graylog_index_set`: an index set using data tiering, such as one created from Graylog's web interface and then imported, was silently switched back to rotation and retention strategies at the next apply that changed it: the provider never sent `use_legacy_rotation`, and Graylog reads a missing value as "no data tiering". The provider now always sends it, and reads `data_tiering` into state, so a plan that would turn data tiering off shows it.
* `graylog_index_set`: an index set using another strategy than `time-size-optimizing` with `delete`, imported or changed outside Terraform, was silently switched to those two at the next apply that changed it, and the plan didn't show it. The strategies are now part of the state, so the plan shows the difference.
* `graylog_index_set`: the refresh right after creating an index set could rarely find it missing, and plan to create it again. Graylog answers reads from a cache that only catches up with a new index set after a short delay. Create now waits up to 5 seconds for the index set to be readable, so the refresh, and the resources that reference it such as streams, only run once Graylog can find it.

## 0.4.0 (December 27, 2026)

ENHANCEMENTS:

* `graylog_event_definition` (resource and data source): a state other than `ENABLED` or `DISABLED` reported by Graylog now produces a warning naming it, instead of silently reading as `enabled = false`.
* `graylog_extractor`, `graylog_stream_output`, `graylog_stream_rule`: resource identity. With Terraform or OpenTofu 1.12 and later, an `import` block can name both parts of the ID (for example `identity = { stream_id = "...", rule_id = "..." }`) instead of the `<parent>/<child>` string, which keeps working. Older versions ignore the identity.

BUG FIXES:

* `graylog_input`: an input created with `started = false` could rarely end up running, with the next plan wanting to stop it. Graylog starts every new input on its own, and when the input took a moment to show up in the cluster's run states, the provider read it as already stopped and sent no stop. Create now waits up to about a second for the input to show up before bringing it to the desired state.
* `graylog_role`: a permission that isn't known until apply, such as `"streams:read:${graylog_stream.app.id}"` for a stream created in the same run, was rejected at plan time with "Empty permission". It is now accepted; a permission that is really empty is still rejected.
* A JSON attribute set to `null` (for example `configuration = jsonencode(var.cfg)` with `var.cfg` null) is now rejected at apply with a clear error. Before, `configuration` crashed the provider on `graylog_event_definition` and `graylog_event_notification`, and on `graylog_input`, `graylog_output` and `graylog_lookup_data_adapter` when `secret_configuration` was also set; elsewhere `null` was sent to Graylog as is. This covers `configuration` on every resource that has one, `notification_parameters` on `graylog_event_definition`, and `converters` on `graylog_extractor` (omit it or use `[]` for no converters).

## 0.3.0 (December 27, 2026)

FEATURES:

* New ephemeral resource `graylog_user_token`: a user API token generated when Terraform needs it and revoked at the end of the plan or apply, never stored in the plan or the state. Use it to pass a token to a write-only argument or another provider's configuration for the duration of a run. `token_ttl` defaults to one hour, so a token Terraform couldn't revoke expires on its own. Requires Terraform or OpenTofu 1.11 or later, like the rest of the provider.

ENHANCEMENTS:

* `graylog_user` data source: new computed `id`, needed for `graylog_user_token`'s `user_id` when the user isn't managed by Terraform.

NOTES:

* New guides: [Getting started](https://github.com/didaurel/terraform-provider-graylog/blob/main/docs/guides/getting-started.md), [Secrets](https://github.com/didaurel/terraform-provider-graylog/blob/main/docs/guides/secrets.md) (what ends up in the state, and when a secret is cleared) and [Compatibility](https://github.com/didaurel/terraform-provider-graylog/blob/main/docs/guides/compatibility.md) (tested versions, timeouts and retries).
* The acceptance suite now runs in CI on Graylog 7.1 and 7.2, each with both Terraform and OpenTofu.
* Releases now include a build provenance attestation for each archive and the `SHA256SUMS` file (check with `gh attestation verify`), and an SPDX SBOM of the provider binary. An OpenSSF Scorecard workflow scores the repository weekly.

BUG FIXES:

* A read (GET) that failed at the network level (timeout, connection refused or reset, connection closed mid-response) failed the whole plan or refresh. It is now retried like a 5xx response: up to 3 retries with backoff, never after Terraform cancels the operation. Writes (POST/PUT/DELETE) still aren't retried after a network error, since Graylog may have applied them already. Each attempt gets the full `timeout` (default 30s), so on an instance that stops responding, a read can take up to 4 times `timeout` before failing; lower `timeout` if you'd rather fail fast.

## 0.2.0 (December 26, 2026)

BREAKING CHANGES:

* Attribute renames, for consistent names across resources. Existing state is migrated automatically on the first plan (schema version 1); only your `.tf` files need updating:
  * `graylog_event_definition`, `graylog_lookup_cache`: `config` → `configuration`.
  * `graylog_event_notification`, `graylog_lookup_data_adapter`: `config` → `configuration`, `secret_config` → `secret_configuration`, `secret_config_version` → `secret_configuration_version`.
  * `graylog_extractor`: `extractor_config` → `configuration`.
  * `graylog_event_definition`: `state` (`"ENABLED"` / `"DISABLED"`) → `enabled` (boolean, default `true`). Replace `state = "DISABLED"` with `enabled = false`.
  * `graylog_stream`: `disabled` → `enabled`, **inverted** (default `true`). Replace `disabled = true` with `enabled = false`. Computed `is_default` / `is_editable` → `default` / `editable`.
  * `graylog_index_set`: computed `creation_date` → `created_at`, like the other resources.
  * The matching data sources expose the new names too: `configuration` (event_definition, event_notification, lookup_cache, lookup_data_adapter, extractor), `enabled` (event_definition, stream) and `default` (stream).

NOTES:

* New [upgrade guide](https://github.com/didaurel/terraform-provider-graylog/blob/main/docs/guides/upgrade-to-0.2.md) for the 0.2.0 renames, an import table in the README, and a CONTRIBUTING.md with the naming and state upgrade conventions.

ENHANCEMENTS:

* `graylog_ldap_authentication_backend`: `default_roles` now accepts role names (e.g. `"Reader"`) as well as IDs, and converts names to IDs before sending them, since Graylog only applies IDs. An unknown name or ID fails the plan instead of being stored and silently ignored. State keeps the form your configuration uses, so 0.1.9 configurations with IDs plan no change. New computed `default_role_ids`: the IDs Graylog actually stores.
* `graylog_role` (resource and data source): new computed `id`, the role ID other objects reference (e.g. `default_roles = [graylog_role.x.id]`).
* `graylog_input`: new computed `secret_keys_set`, the encrypted configuration keys Graylog reports as set (never their values).
* `graylog_output`: new computed `secret_keys_set`, the `secret_configuration` keys sent on the last create/update (Graylog has no notion of a secret output field to read it back from). Since Read can't compute it, it stays null for an imported output and for any output created with 0.1.x, until its next apply.

BUG FIXES:

* `graylog_ldap_authentication_backend`: role names stored in `default_roles` by 0.1.8, whose documentation said to use names, granted no role at all (Graylog ignores them). The first plan with 0.2.0 now shows an update that replaces them with the matching role IDs.
* `graylog_input`: an input could stay stopped after an apply although `started = true`. Updating a running input (or its static fields) makes Graylog restart it asynchronously, and a start request sent during that restart was lost. The provider now waits for the run state to settle after each create/update, and resends start/stop if it doesn't match `started` (up to 3 times). This adds a fraction of a second to each input create/update.
* `graylog_event_definition`, `graylog_event_notification`, `graylog_lookup_cache`, `graylog_lookup_data_adapter`: keys that Graylog adds inside nested objects of the JSON configuration no longer cause a diff or a failed apply. For example, an aggregation `series` entry written without `field` (`count`) or without `whole_number` (`avg`) made the apply fail with "Provider produced inconsistent result after apply". Only top-level keys were filtered before; nested objects and same-length arrays are now filtered against your config too.

## 0.1.9 (December 24, 2026)

NOTES:

* `graylog_ldap_authentication_backend`: `default_roles` takes role IDs, not names. The documentation and example said names (`["Reader"]`): Graylog accepts a name without error, but users provisioned through the backend then get no role. If you used names, replace them with IDs (`GET /api/authz/roles`). Documentation only, no code change.

## 0.1.8 (December 24, 2026)

FEATURES:

* **New Resource:** `graylog_stream_output` attaches an output to a stream (`/streams/{id}/outputs`). One resource per stream/output pair; outputs attached outside Terraform are left alone. Import with `<stream_id>/<output_id>`. Earlier docs said Graylog had no API for this, which was wrong.

ENHANCEMENTS:

* provider: new `ca_certificate` (PEM CA certificate(s) trusted in addition to the system pool), `insecure_skip_verify` and `timeout` (seconds per request, default 30) attributes, also settable via `GRAYLOG_CA_CERTIFICATE`, `GRAYLOG_INSECURE_SKIP_VERIFY` and `GRAYLOG_TIMEOUT`. `insecure_skip_verify = true` raises a warning. TLS 1.2 is now the minimum version.
* provider: every Graylog API request is now logged at DEBUG (method, path, status, duration, attempt; never bodies or headers) and every retry at WARN. Enable with `TF_LOG=DEBUG` (or `TF_LOG_PROVIDER=DEBUG`).
* provider: requests now send `User-Agent: Terraform/<version> terraform-provider-graylog/<version>` (was Go's default `Go-http-client/1.1`), which helps find the provider's calls in Graylog or reverse-proxy logs. A `User-Agent` set in `headers` still takes precedence.
* `graylog_output`: new write-only `secret_configuration` attribute (with `secret_configuration_version`), like `graylog_input`'s. Its keys are merged into the configuration sent to Graylog on every create/update, but never stored in plan or state. Graylog doesn't encrypt any output field and its `is_sensitive` flag is unreliable (e.g. a private key such as `mtls_client_key` isn't flagged), so you choose which keys are secret. `configuration` itself is still stored in state.

NOTES:

* `graylog_output`: importing an output stores its whole configuration in state, secrets included, because Graylog returns every output field in clear and there is no configuration to filter against yet. The import now warns about it; declare the secret keys in `secret_configuration` and run `apply` right after the import to drop them from state.
* `graylog_output`: if Graylog pads an output's `configuration` with server-side-default keys, your first `apply` after upgrading may show an in-place update to `configuration` (dropping those keys from state). This is expected and settles after that one `apply`.

BUG FIXES:

* `graylog_stream_output`: creating a stream/output pair that is already attached now fails with an "already attached" error suggesting `terraform import`, instead of silently adopting it (a later destroy would have detached an attachment Terraform never created).
* provider: the configuration-time check now really verifies the credentials (`GET /system`, 401 on bad credentials). Graylog's API root answers 200 without authentication, so wrong credentials used to pass the check and only fail on the first real call. A 403 (authenticated, limited permissions) is not an error.
* provider: the `User-Agent` no longer contains an empty `Terraform/` when the Terraform version is unknown.
* provider: a POST answered with 503 is no longer retried (only 429 is). A reverse proxy can return 503 after forwarding the request, so the retry could create the same object twice. PUT/DELETE are still retried on 503, and GET on 500/502/503/504.
* provider: a trailing slash in `endpoint` (e.g. `https://graylog.example.com/api/`) produced double-slash request paths (`/api//roles/...`), which Graylog answers with 404 — so a refresh could silently drop every resource from state. Trailing slashes are now stripped.
* provider: the endpoint is now checked once at configuration time (`GET <endpoint>/` must return Graylog's API root JSON). A wrong endpoint (missing `/api`, or a reverse proxy answering 404) now fails with a clear error instead of every resource being read as "deleted outside Terraform" and dropped from state.
* `graylog_output`: `configuration` is now filtered down to the keys in your own configuration, like `graylog_input` and the other resources with a polymorphic config, so server-side-default keys echoed back by Graylog can't cause a "Provider produced inconsistent result after apply" error or a permanent diff.

## 0.1.7 (December 22, 2026)

NOTES:

* Tested against Graylog 7.2.3.
* `graylog_input`: if you already manage an input whose `configuration` was padded by one of the bugs fixed below, your first `apply` after upgrading will show an in-place update to `configuration` (dropping the extra server-side-default keys that had been stored in state). This is expected, not a regression — it settles after that one `apply`.

BUG FIXES:

* `graylog_event_definition`, `graylog_event_notification`, `graylog_lookup_table`, `graylog_lookup_cache`, `graylog_lookup_data_adapter`, `graylog_ldap_authentication_backend` data sources (lookup by title/name): fixed a title/name lookup only reading the first page (50 items) of Graylog's paginated list endpoints — on an instance with more than 50 of one of these, a title past the first page could wrongly report "not found", or a duplicate title past the first page could go undetected instead of erroring as ambiguous. Resources aren't affected — they only ever look up by id.
* `graylog_input`: fixed two "Provider produced inconsistent result after apply" bugs on update, both real-world-reported — (1) `creator_user_id` was treated as immutable (`UseStateForUnknown`), but Graylog re-stamps it to whoever performs the update, not just whoever created the input; (2) some input types (confirmed on GELF HTTP with TLS enabled) pad `configuration`'s response with extra server-side-default keys the user never set, which were being stored verbatim instead of filtered down to the user's own configuration — same padding problem already fixed for `graylog_event_definition`/`graylog_event_notification`/`graylog_lookup_cache`/`graylog_lookup_data_adapter`, now applied here too.

## 0.1.6 (December 18, 2026)

FEATURES:

* **New Data Source:** `graylog_stream_rule`
* **New Data Source:** `graylog_pipeline_connection`
* **New Data Source:** `graylog_entity_share`
* **New Data Source:** `graylog_user_token`
* **New Data Source:** `graylog_extractor`
* **New Data Source:** `graylog_event_notification`
* **New Data Source:** `graylog_event_definition`
* **New Data Source:** `graylog_ldap_authentication_backend`

## 0.1.5 (December 17, 2026)

FEATURES:

* **New Data Source:** `graylog_input`
* **New Data Source:** `graylog_output`
* **New Data Source:** `graylog_pipeline`
* **New Data Source:** `graylog_lookup_table`
* **New Data Source:** `graylog_lookup_cache`
* **New Data Source:** `graylog_lookup_data_adapter`
* **New Data Source:** `graylog_grok_pattern`
* **New Data Source:** `graylog_pipeline_rule`

BUG FIXES:

* `graylog_input`: fixed a race where creating/updating an input with more than one `static_fields` entry could leave it `TERMINATED` instead of `RUNNING` — each static field add/delete triggers an internal restart on Graylog's side, and doing several back to back (with no delay between them) could make two of those restarts overlap and leave the input dead rather than running. `started`/`state` are now asserted explicitly after static field changes instead of only on a desired-value change.

## 0.1.4 (December 17, 2026)

NOTES:

* `provider`: if your `endpoint` was being transparently redirected (e.g. `http://` to `https://` by a reverse proxy), requests will now fail with a clear "API endpoint redirected" error instead of silently following it — update `endpoint` to the final URL directly.

FEATURES:

* **New Resource:** `graylog_output`
* **New Resource:** `graylog_ldap_authentication_backend`
* **New Resource:** `graylog_entity_share`

ENHANCEMENTS:

* `graylog_input`: new `static_fields` attribute (key/value fields added to every message from the input)
* `provider`: `endpoint` not using `https://` now produces a warning (credentials and custom `headers` would otherwise be sent in clear text)
* `provider`: a 429/503 response is now retried with backoff (honoring `Retry-After`); a 500/502/504 is also retried, but only for GET, since retrying it for a POST/PUT/DELETE could duplicate a side effect that already took place server-side
* `provider`: no longer follows HTTP redirects — Graylog's API has no legitimate reason to issue one, and following one could leak custom `headers` to an unintended host
* `graylog_pipeline_rule`/`graylog_pipeline`: `title` is now shown at plan time (derived from `source`'s `rule "NAME"`/`pipeline "NAME"` line) instead of always "(known after apply)" on an update
* `graylog_lookup_data_adapter`: new `secret_config`/`secret_config_version`/`secret_keys_set` attributes, the same write-only pattern as `graylog_input`/`graylog_event_notification`, so credential-bearing config keys (API keys, bind passwords, ...) no longer have to be stored in plaintext in state via `config` — a key set in both `config` and `secret_config` is rejected at plan time, since it would otherwise land back in state in plain text

BUG FIXES:

* Bumped to Go 1.26.12, `golang.org/x/net` to v0.64.0, and `google.golang.org/grpc` to v1.83.2, fixing 8 vulnerabilities flagged by `govulncheck`: 5 in the Go toolchain's `net/http`/`crypto/x509` and `x/net`'s HTTP/2 code (GO-2026-7052, GO-2026-7051, GO-2026-7049, GO-2026-6859, GO-2026-6809), and 3 in `grpc`'s HTTP/2 transport, used by the Terraform plugin protocol (GO-2026-6443, GO-2026-6348, GO-2026-6061)

## 0.1.3 (December 14, 2026)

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
