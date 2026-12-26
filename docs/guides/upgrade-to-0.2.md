---
page_title: "Upgrading to 0.2.0"
subcategory: ""
description: |-
  Attribute renames in 0.2.0, and how to update your configuration.
---

# Upgrading to 0.2.0

0.2.0 renames several attributes so every resource uses the same names for the same things. **Your state is migrated automatically** on the first plan with 0.2.0 (schema version 1); only your `.tf` files need to change. Once they do, the plan should show no changes, apart from the cases listed in [Expected plan changes](#expected-plan-changes).

## Before you start

1. Make sure the plan is empty with your current 0.1.x version, so any change you see later comes from the upgrade.
2. Back up your state: `terraform state pull > graylog-0.1.tfstate` (or `tofu state pull`). A state migrated by 0.2.0 can no longer be read by 0.1.x, so going back means restoring this backup.

## Steps

1. Change the version constraint:

   ```terraform
   terraform {
     required_providers {
       graylog = {
         source  = "didaurel/graylog"
         version = "~> 0.2.0"
       }
     }
   }
   ```

2. Update your configuration with the renames below.
3. Run `terraform init -upgrade`, then `terraform plan`.

If you forgot a rename, the plan fails with an error such as `An argument named "config" is not expected here`, before anything is changed.

## Renamed attributes

| Resource | 0.1.x | 0.2.0 |
|---|---|---|
| `graylog_event_definition` | `config` | `configuration` |
| `graylog_event_definition` | `state = "ENABLED"` / `"DISABLED"` | `enabled = true` / `false` (default `true`) |
| `graylog_event_notification` | `config`, `secret_config`, `secret_config_version` | `configuration`, `secret_configuration`, `secret_configuration_version` |
| `graylog_lookup_cache` | `config` | `configuration` |
| `graylog_lookup_data_adapter` | `config`, `secret_config`, `secret_config_version` | `configuration`, `secret_configuration`, `secret_configuration_version` |
| `graylog_extractor` | `extractor_config` | `configuration` |
| `graylog_stream` | `disabled = true` / `false` | `enabled = false` / `true` (**inverted**, default `true`) |
| `graylog_stream` | `is_default`, `is_editable` (computed) | `default`, `editable` |
| `graylog_index_set` | `creation_date` (computed) | `created_at` |

The data sources of the same name expose the new names too: `configuration` (event_definition, event_notification, lookup_cache, lookup_data_adapter, extractor), `enabled` (event_definition, stream) and `default` (stream). Update any reference such as `data.graylog_stream.x.is_default`.

### Examples

```terraform
# 0.1.x
resource "graylog_event_definition" "errors" {
  state  = "DISABLED"
  config = jsonencode({ ... })
}

# 0.2.0
resource "graylog_event_definition" "errors" {
  enabled       = false
  configuration = jsonencode({ ... })
}
```

```terraform
# 0.1.x
resource "graylog_event_notification" "webhook" {
  config                = jsonencode({ url = "https://hooks.example.com" })
  secret_config         = jsonencode({ basic_auth = var.webhook_auth })
  secret_config_version = "1"
}

# 0.2.0
resource "graylog_event_notification" "webhook" {
  configuration                = jsonencode({ url = "https://hooks.example.com" })
  secret_configuration         = jsonencode({ basic_auth = var.webhook_auth })
  secret_configuration_version = "1"
}
```

```terraform
# 0.1.x: a paused stream
resource "graylog_stream" "archive" {
  disabled = true
}

# 0.2.0
resource "graylog_stream" "archive" {
  enabled = false
}
```

A stream that didn't set `disabled` needs no change: `enabled` defaults to `true`, like `disabled` defaulted to `false`. Likewise, an event definition that didn't set `state` needs no change: `enabled` defaults to `true`, like `state` defaulted to `"ENABLED"`.

## Expected plan changes

- **`graylog_ldap_authentication_backend` with role names stored by 0.1.8.** 0.1.8's documentation said `default_roles` took role names. Graylog stores a name without complaint but only applies role IDs, so those roles were never granted. 0.2.0 accepts names or IDs and converts names to IDs, so the first plan shows an update to `default_role_ids` that stores the IDs. Apply it. If you followed 0.1.9's documentation and used IDs, there is no change; you can now write names instead (`default_roles = ["Reader"]`).
- **A role in `default_roles` that doesn't exist** now fails the plan, instead of being stored and ignored.

New computed attributes appear in state without any planned change: `id` on `graylog_role`, `default_role_ids` on `graylog_ldap_authentication_backend`, and `secret_keys_set` on `graylog_input` and `graylog_output`. On an output created with 0.1.x, `secret_keys_set` stays null until its next apply, since Graylog has no record of which keys were secret.

See the [changelog](https://github.com/didaurel/terraform-provider-graylog/blob/main/CHANGELOG.md) for everything else in 0.2.0.
