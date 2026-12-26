# Contributing

Thanks for helping. This file lists the conventions this provider follows, so new resources and attributes stay consistent with the existing ones. See the [README](README.md#developing) for the `make` targets.

## Development loop

```sh
make build && make test && make lint    # no Graylog needed
make docs                               # after any schema Description or examples/ change
```

Acceptance tests (`make testacc`) create, update and destroy real objects, so run them against a disposable Graylog only. [`testacc/docker-compose.yml`](testacc/docker-compose.yml) is the same stack CI uses:

```sh
docker compose -f testacc/docker-compose.yml up -d
# once Graylog answers on :9000, create a token for admin (throwaway password
# "admin"), same commands as CI (.github/workflows/test.yml)
user_id="$(curl -s -u admin:admin -H 'X-Requested-By: cli' http://localhost:9000/api/users/admin | jq -r '.id')"
token="$(curl -s -u admin:admin -H 'X-Requested-By: cli' -X POST "http://localhost:9000/api/users/${user_id}/tokens/ci" | jq -r '.token')"
GRAYLOG_ENDPOINT=http://localhost:9000/api GRAYLOG_TOKEN="$token" make testacc
docker compose -f testacc/docker-compose.yml down -v
```

CI runs the acceptance suite on Graylog 7.2 and 7.1, each with Terraform and with OpenTofu. To reproduce the 7.1 column locally, add the override: `COMPOSE_FILE=docker-compose.yml:graylog-7.1/docker-compose.yml` (run from `testacc/`). For OpenTofu, also set `TF_ACC_TERRAFORM_PATH=$(command -v tofu)` and `TF_ACC_PROVIDER_HOST=registry.opentofu.org`.

The migration tests (`migration_test.go`) download the last 0.1.x release from the registry, so they need network access.

To try a change by hand in a real plan, [`dev/`](dev/README.md) is a small configuration wired to `make install`.

CI fails if `make docs` would change `docs/`, if `gofmt`, `go vet` or `golangci-lint` report anything, or if a test fails.

## Attribute names

Use the same name for the same thing across resources:

| Concept | Name | Notes |
|---|---|---|
| Type-specific JSON configuration | `configuration` | `jsonencode(...)` string, `jsontypes.Normalized`. Not `config`, nor `<resource>_config`. |
| Its secret part | `secret_configuration` + `secret_configuration_version` | `WriteOnly`, `Sensitive`; the version is required with it (`RequiredTogether`), since a write-only value alone never produces a diff. |
| Which secret keys are set | `secret_keys_set` | Computed set of key names, never values. Read from Graylog's `{"is_set": true}` when it has one, otherwise the keys last sent. |
| A single write-only secret | `<name>_wo` + `<name>_wo_version` | e.g. `password_wo`, `system_user_password_wo`. |
| Creation timestamp | `created_at` | Normalized with `normalizeTimestamp`. |
| On/off state | `enabled` | A positive boolean, `true` by default: not `disabled`, nor a string state. |
| Other booleans | plain adjective | `default`, `editable`, `read_only`: no `is_` prefix. |
| References to other objects | their ID | Accept a name too when users naturally write one, and resolve it (see `role_refs.go`). |

Data sources use the same names as their resource.

## Schema rules

- **Optional + Computed needs a `Default`.** Without one, removing the attribute from the configuration keeps the old value in state forever.
- **`UseStateForUnknown` only when the value never changes in place** (IDs, creation fields). A computed attribute that can change on update (e.g. `secret_keys_set`) must stay unknown in the plan, or the apply fails with "Provider produced inconsistent result".
- **Filter what Graylog pads.** Graylog echoes JSON configurations back with extra default keys, nested ones included. Map them to state through `filterToReference` (`config_filter.go`), with the plan or prior state as the reference, never verbatim.
- **Secrets never reach state.** Read write-only values from `req.Config`: the framework nulls them out of the plan. Keep secret keys out of `configuration` in state, and add a `ModifyPlan` check for a secret placed in the wrong attribute when the resource can tell.
- **Guard the client in `ModifyPlan`.** `r.client` is nil when the provider isn't configured (e.g. `terraform validate` without credentials): return before any API call.
- **Comment Graylog behaviour you relied on**, with how and when it was confirmed (e.g. "confirmed empirically, 2026-12-25"). Graylog's API documentation is often incomplete; these comments are what the next change relies on.

## Breaking changes and state upgrades

A rename, removal or type change of an attribute needs a state upgrade:

1. Bump the resource's schema `Version` **once per release**. Several changes landing before the same release share one version, and one upgrader: extend that version's upgrader rather than adding a new version.
2. Implement `UpgradeState` with `rawStateUpgrader` (`state_upgrade.go`), composing `renameAttributes`, `convertAttribute` and `chain`. Upgraders receive the state at its original version and must return the current one directly: version `n` must apply every change since `n`.
3. Add a migration test in `migration_test.go`: create the resource with the last release from the registry (`ExternalProviders`), then plan with this provider, and expect an empty plan.
4. Check that the test catches a mistake: remove one transform and confirm it fails (usually with `unsupported attribute`).
5. List the change under `BREAKING CHANGES` in `CHANGELOG.md`, and in the upgrade guide (`templates/guides/`).

Adding a computed attribute needs no version bump: it is null in old states until the next read.

## Tests

- **Unit tests** for pure logic (filters, upgraders, resolvers). Extract the logic into a function that doesn't need a live plan or client to make this possible.
- **Acceptance tests** for every resource: create, import (`ImportStateVerify`), update, and `CheckDestroy` against the API. Add `plancheck.ExpectEmptyPlan()` in `PostApplyPostRefresh` to catch diffs that appear after a refresh.
- **Regression tests first:** reproduce a bug with a failing test, then fix it.
- **Out-of-band changes** (`PreConfig` calling the client) for drift detection: a secret cleared in the UI, a value stored by an older version.
- Use `acctest.RandomWithPrefix("tf-acc-...")` for names, and a random port for inputs.

## Changelog and commits

- Add an entry under `## Unreleased` in `CHANGELOG.md` for every user-visible change, in the matching section: `BREAKING CHANGES`, `FEATURES`, `ENHANCEMENTS`, `BUG FIXES` or `NOTES`. Internal refactors need none.
- The release workflow requires a dated heading for the tag (`## 0.2.0 (January 5, 2027)`): rename `Unreleased` when releasing.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`, `docs:`, `refactor:`, `test:`, with `!` for a breaking change (`feat!:`).
