# Terraform Provider for Graylog

A Terraform/OpenTofu provider for managing [Graylog](https://graylog.org/) resources: roles, users, streams and stream rules, index sets, inputs and extractors, user tokens, and alerting (event notifications and event definitions).

Full resource and data source documentation is on the [Terraform Registry](https://registry.terraform.io/providers/didaurel/graylog/latest/docs) (rendered from [`docs/`](docs/), generated from the provider's own schema — see [Developing](#developing) below).

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) or [OpenTofu](https://opentofu.org/docs/intro/install/) >= 1.11 (a few resources use write-only attributes for secrets, which need this version)
- [Go](https://go.dev/doc/install) >= 1.25 (only to build the provider from source)
- A Graylog instance reachable over HTTP(S), and either a username/password or an API token — tested against Graylog 7.2.3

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

## Developing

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

## License

[Mozilla Public License 2.0](LICENSE)
