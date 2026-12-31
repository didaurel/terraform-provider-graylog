# Terraform Provider for Graylog

A Terraform/OpenTofu provider for managing [Graylog](https://graylog.org/) resources: roles, users, streams and stream rules, index sets, inputs and extractors, user tokens, and alerting (event notifications and event definitions).

Full resource and data source documentation is on the [Terraform Registry](https://registry.terraform.io/providers/didaurel/graylog/latest/docs) (rendered from [`docs/`](docs/), generated from the provider's own schema — see [Developing](#developing) below).

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) or [OpenTofu](https://opentofu.org/docs/intro/install/) >= 1.11 (a few resources use write-only attributes for secrets, which need this version)
- [Go](https://go.dev/doc/install) >= 1.26 (only to build the provider from source)
- A Graylog instance reachable over HTTP(S), and either a username/password or an API token — tested against Graylog 7.1 and 7.2 (see [Compatibility](docs/guides/compatibility.md))

## Using the provider

```terraform
terraform {
  required_providers {
    graylog = {
      source = "didaurel/graylog"
    }
  }
}

provider "graylog" {
  endpoint  = "https://graylog.example.com/api"
  auth_type = "token"
  token     = var.graylog_token
}

variable "graylog_token" {
  type      = string
  sensitive = true
}
```

See [`examples/provider/provider.tf`](examples/provider/provider.tf) and [`docs/`](docs/) for the full set of provider settings, resources, and data sources, each with its own example and (where relevant) import instructions.

**New to the provider?** Start with the [Getting started](docs/guides/getting-started.md) guide. [Secrets](docs/guides/secrets.md) explains what ends up in the state.

**Upgrading from 0.1.x?** 0.2.0 renames several attributes (state is migrated automatically): see the [upgrade guide](docs/guides/upgrade-to-0.2.md).

## Importing existing objects

Every resource except `graylog_user_token` can be imported. The ID to pass to `terraform import` (or an `import` block) is:

| Resource | Import ID | Example |
|---|---|---|
| `graylog_cluster_config` | the class name | `org.graylog.plugins.sidecar.system.SidecarConfiguration` |
| `graylog_content_pack_installation` | `<pack_id>/<installation_id>` | `4d9d4d8f-2b9a-4d16-a3c5-3e8f7b1c2a90/5f3759df1234567890abcdef` |
| `graylog_dashboard` | ID | `5f3759df1234567890abcdef` |
| `graylog_entity_share` | the entity's GRN | `grn::::stream:6b205632afdc76f8059bf2d9` |
| `graylog_event_definition` | ID | `5f3759df1234567890abcdef` |
| `graylog_event_notification` | ID | `5f3759df1234567890abcdef` |
| `graylog_extractor` | `<input_id>/<extractor_id>` | `5f3759df1234567890abcdef/ecfba250-f46e-11f1-a8bb-3e7603b75dc4` |
| `graylog_grok_pattern` | ID | `6b1fff91afdc76f8059bbfcc` |
| `graylog_index_set` | ID (not the title) | `5f3759df1234567890abcdef` |
| `graylog_index_set_default_template` | `default` | `default` |
| `graylog_index_set_template` | ID | `5f3759df1234567890abcdef` |
| `graylog_input` | ID | `5f3759df1234567890abcdef` |
| `graylog_ldap_authentication_backend` | ID | `6b205632afdc76f8059bf2d9` |
| `graylog_lookup_cache` | ID | `6b203674afdc76f8059bde4a` |
| `graylog_lookup_data_adapter` | ID | `6b203639afdc76f8059bde25` |
| `graylog_lookup_table` | ID | `6b2036a6afdc76f8059bde68` |
| `graylog_message_processors` | `default` | `default` |
| `graylog_output` | ID | `6b205632afdc76f8059bf2d9` |
| `graylog_pipeline` | ID | `6b2010cdafdc76f8059bc8ca` |
| `graylog_pipeline_connection` | the **stream's** ID | `6b202b92afdc76f8059bd862` |
| `graylog_pipeline_rule` | ID | `6b200303afdc76f8059bc1b0` |
| `graylog_role` | name | `developers` |
| `graylog_saved_search` | ID | `5f3759df1234567890abcdef` |
| `graylog_sidecar_collector` | ID | `5f3759df1234567890abcdef` |
| `graylog_sidecar_configuration` | ID | `5f3759df1234567890abcdef` |
| `graylog_sidecar_configuration_assignment` | `<node_id>/<configuration_id>` | `0f8a3e52-6c4d-4b1e-9a7f-2d5c8b6e1a34/5f3759df1234567890abcdef` |
| `graylog_sidecar_configuration_variable` | ID | `5f3759df1234567890abcdef` |
| `graylog_stream` | ID | `5f3759df1234567890abcdef` |
| `graylog_stream_output` | `<stream_id>/<output_id>` | `5f3759df1234567890abcdef/5f3759df1234567890abcde0` |
| `graylog_stream_rule` | `<stream_id>/<rule_id>` | `5f3759df1234567890abcdef/5f3759df1234567890abcde0` |
| `graylog_user` | username | `jdoe` |

`graylog_user_token` can't be imported: Graylog only returns a token's value when it is created. `graylog_content_pack` can't be imported either: for a content pack uploaded outside Terraform, give its ID and revision to `graylog_content_pack_installation` directly.

With Terraform or OpenTofu 1.12 and later, the three resources with a composite ID (`graylog_extractor`, `graylog_stream_output`, `graylog_stream_rule`) can also be imported with an `identity` in the `import` block, which names both parts instead of joining them with a slash.

After an import, check the first plan before applying:

- **JSON `configuration`** (event definitions, event notifications, inputs, lookup caches and data adapters): with no `.tf` to compare against yet, the import reads back every key Graylog returns, so the first plan may show an in-place update. Applying it resets keys missing from your `.tf` to Graylog's defaults: copy into your `.tf` whatever you want to keep.
- **Secrets**: Graylog returns output and lookup data adapter configurations in clear, so the imported state contains their secrets until the next apply. Declare those keys in `secret_configuration` and apply right after the import. Write-only attributes (`secret_configuration`, `system_user_password_wo`, `password_wo`) can't be read back, and event notifications and LDAP backends clear an omitted secret on update: set them before applying.

Each resource's page in [`docs/resources/`](docs/resources/) has the details.

## Developing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the conventions (attribute names, state upgrades, tests).

```sh
make build    # compile the provider binary
make install  # build and install it under ~/.terraform.d/plugins for local testing
make test     # unit tests (no Graylog instance needed)
make testacc  # acceptance tests — needs GRAYLOG_ENDPOINT/GRAYLOG_TOKEN (or
              # GRAYLOG_USERNAME/GRAYLOG_PASSWORD) pointing at a real,
              # disposable Graylog instance: every resource is actually
              # created, read, updated, and destroyed against it
make docs     # regenerate docs/ from the schema and examples/ — run this
              # whenever a schema Description or an examples/ file changes;
              # CI fails the build if it would produce a diff
```

For local, pre-publication testing against a real Terraform/OpenTofu configuration, use [`dev_overrides`](https://developer.hashicorp.com/terraform/cli/config/config-file#development-overrides-for-provider-developers) in `~/.terraformrc` (`~/.tofurc` for OpenTofu) to point the provider source address straight at this repo's built binary, instead of a registry install.

## Releasing

Tagging a commit `vX.Y.Z` and pushing the tag triggers [`.github/workflows/release.yml`](.github/workflows/release.yml), which runs [GoReleaser](https://goreleaser.com/) ([`.goreleaser.yml`](.goreleaser.yml)) to build, checksum, GPG-sign, and publish a GitHub release with the artifacts the Terraform/OpenTofu registry expects — see [Publishing Providers](https://developer.hashicorp.com/terraform/registry/providers/publishing) for the registry side of this (linking the GitHub repo and GPG key once, the first time).

The workflow refuses a tag whose commit isn't on `main`, so a release only ships code whose merge passed the required checks, acceptance tests included. It also refuses a tag without a dated `## X.Y.Z (Month D, YYYY)` heading in [`CHANGELOG.md`](CHANGELOG.md).

Each release also carries a build provenance attestation for every archive and the `SHA256SUMS` file, and an SPDX SBOM of the provider binary (`terraform-provider-graylog_X.Y.Z_sbom.spdx.json`). To check that an archive was built by this repository's release workflow:

```sh
gh attestation verify terraform-provider-graylog_X.Y.Z_linux_amd64.zip --repo didaurel/terraform-provider-graylog
```

## License

[Mozilla Public License 2.0](LICENSE)
