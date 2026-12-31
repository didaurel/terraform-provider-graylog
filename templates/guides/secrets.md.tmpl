---
page_title: "Secrets"
subcategory: ""
description: |-
  How passwords, tokens and other secrets are passed to Graylog, and what ends up in the state.
---

# Secrets

Terraform's state is a plain JSON file: a value marked `sensitive` is hidden from the plan output, but still written to the state in clear. This provider therefore takes secrets through **write-only** arguments, which Terraform passes to the provider during an apply but never stores in the plan or the state. They need Terraform or OpenTofu 1.11 or later.

## Provider credentials

The provider's `token`, `password` and `headers` are never stored in the state. Still, keep them out of `.tf` files: set `GRAYLOG_TOKEN` (or `GRAYLOG_USERNAME` and `GRAYLOG_PASSWORD`) in the environment, or pass them through a variable fed by your CI's secret store.

## Write-only arguments

| Resource | Write-only argument | Version argument | Omitted on an update |
|---|---|---|---|
| `graylog_user` | `password_wo` | `password_wo_version` | password unchanged |
| `graylog_ldap_authentication_backend` | `system_user_password_wo` | `system_user_password_wo_version` | **password cleared** |
| `graylog_input` | `secret_configuration` | `secret_configuration_version` | secrets unchanged |
| `graylog_event_notification` | `secret_configuration` | `secret_configuration_version` | **secrets cleared** |
| `graylog_output` | `secret_configuration` | `secret_configuration_version` | **secrets cleared** |
| `graylog_lookup_data_adapter` | `secret_configuration` | `secret_configuration_version` | **secrets cleared** |
| `graylog_sidecar_configuration_variable` | `content_wo` (instead of `content`) | `content_wo_version` | value unchanged |
| `graylog_content_pack_installation` | `parameters_wo` (next to `parameters`) | `parameters_wo_version` | **reinstalled with the defaults** |

`secret_configuration` is a JSON object with the type-specific keys that hold secrets (for example `tls_key_password` for a GELF TCP input, or `basic_auth` for an HTTP notification). Keep the other keys in `configuration`.

### Changing a secret: bump the version

Since a write-only value is never stored, Terraform can't compare it with the previous one: changing only the secret produces no plan. Each write-only argument therefore comes with a version argument, an arbitrary string. Change it whenever the secret changes:

```terraform
resource "graylog_user" "jdoe" {
  username   = "jdoe"
  email      = "jdoe@example.com"
  first_name = "Jane"
  last_name  = "Doe"
  roles      = ["Reader"]

  password_wo         = var.jdoe_password
  password_wo_version = "2" # was "1": sends the new password
}

variable "jdoe_password" {
  type      = string
  sensitive = true
  ephemeral = true # never stored in the plan either
}
```

A variable marked `ephemeral = true` can only be used in write-only arguments and other ephemeral contexts, which guarantees it never reaches the plan or the state.

### Keep the secret in the configuration

For the resources marked **cleared** in the table, Graylog erases a secret that an update doesn't send. The provider resends the write-only value on every update, so keep it in the configuration for as long as the secret should stay set. Removing it from the configuration removes it from Graylog at the next update. For event notifications, lookup data adapters and LDAP backends, the plan shows a warning when that is about to happen.

For `graylog_user` and `graylog_input`, Graylog keeps a secret that an update omits. Removing a key from `secret_configuration` leaves it set in Graylog.

A content pack installation can't be updated: changing `parameters_wo_version` uninstalls and installs again, which recreates the pack's entities with new IDs. Removing `parameters_wo` and its version reinstalls with the declared defaults; removing one parameter from `parameters_wo` takes effect with a new `parameters_wo_version`, like any change of its values.

### What the state shows instead

The state never holds the secret, but some resources tell you whether it is set:

- `secret_keys_set` (`graylog_input`, `graylog_event_notification`, `graylog_output`, `graylog_lookup_data_adapter`): the keys that are set, without their values. On `graylog_input` and `graylog_event_notification`, Graylog reports them. On `graylog_output` and `graylog_lookup_data_adapter`, Graylog has no notion of a secret field, so the list is what the provider last sent.
- `system_user_password_set` (`graylog_ldap_authentication_backend`): whether Graylog has a bind password. If someone clears it in the web interface, the next plan shows an update that sends it again.

## Values that do reach the state

- **`graylog_user_token.token`.** Graylog returns a token's value only once, when it is created, so the provider keeps it in the state (marked `sensitive`) for you to read. Protect the state accordingly: an encrypted remote backend, with restricted access. If the token is only needed during the run (to configure another provider, or for a write-only argument), use the [ephemeral `graylog_user_token`](https://registry.terraform.io/providers/didaurel/graylog/latest/docs/ephemeral-resources/user_token) instead: it is generated when Terraform needs it, revoked at the end of the plan or apply, and never stored.
- **Sidecar configuration templates and variables.** A `graylog_sidecar_configuration`'s `template` is stored in the state in clear, and so is a `graylog_sidecar_configuration_variable`'s `content` (marked `sensitive`, which only hides it from the plan output). For a password or a key, set the variable with `content_wo` and interpolate its `reference` into the template: the value then never reaches the state. It is not a secret store, though: Graylog serves variables in clear to the sidecars and to the users allowed to read sidecar configurations.
- **Importing an object with secrets.** Graylog returns some secret fields in clear: an output's whole configuration, for example. Importing such an object brings them into the state, and the provider warns about it. The next apply, with those keys in `secret_configuration`, keeps only the keys of `configuration` in the state. Encrypted input fields are not affected: Graylog only reports whether they are set.
- **Content packs.** A `graylog_content_pack`'s `content` is stored in the state in clear, like the pack itself in Graylog: don't write credentials in it. Declare them as parameters of the pack instead, and give their values in `graylog_content_pack_installation`'s `parameters_wo`. Its `parameters` are marked `sensitive`, but stored in clear. Importing an installation brings every parameter into `parameters`, secrets included, since Graylog returns them in clear, and the provider warns about it: move the secret ones to `parameters_wo`, with a first `parameters_wo_version`; if the values are the same, the next apply removes them from the state without reinstalling. Graylog itself keeps the installation's parameters in clear, readable by users allowed to read content packs.
- **Secrets put in `configuration`.** Nothing prevents writing a password in `configuration` instead of `secret_configuration`, but it is then stored in clear like any other argument.
