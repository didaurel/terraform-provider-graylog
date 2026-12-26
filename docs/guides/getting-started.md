---
page_title: "Getting started"
subcategory: ""
description: |-
  Connect the provider to Graylog and manage a first index set, stream and stream rule.
---

# Getting started

This guide connects the provider to a Graylog instance and creates an index set, a stream that routes messages to it, and a stream rule. It takes about ten minutes.

You need Terraform or OpenTofu 1.11 or later, and a Graylog user allowed to manage what you plan to manage. Users, roles, inputs and index sets need an admin user. See [Compatibility](https://registry.terraform.io/providers/didaurel/graylog/latest/docs/guides/compatibility) for the tested Graylog versions.

## 1. Create an API token

The provider accepts a username and password, but an API token is easier to rotate and to revoke. A token acts with the permissions of the user it belongs to.

In the Graylog web interface, go to **System → Users and Teams**, open the user, and choose **Edit tokens**. Name the token (for example `terraform`) and copy its value: Graylog shows it only once.

## 2. Configure the provider

Pass the endpoint and the token through environment variables, so the token is never written in a `.tf` file:

```sh
export GRAYLOG_ENDPOINT="https://graylog.example.com/api"
export GRAYLOG_TOKEN="<the token from step 1>"
```

The endpoint is the API URL, so it ends with `/api`. With a token set, `auth_type` defaults to `token`, so the provider block can stay empty:

```terraform
terraform {
  required_providers {
    graylog = {
      source  = "didaurel/graylog"
      version = "~> 0.2"
    }
  }
}

provider "graylog" {
  # Read from GRAYLOG_ENDPOINT and GRAYLOG_TOKEN.
}
```

If Graylog uses a certificate from an internal CA, add `ca_certificate = file("ca.pem")` rather than `insecure_skip_verify`. If it is slow to answer, raise `timeout` (see [Compatibility](https://registry.terraform.io/providers/didaurel/graylog/latest/docs/guides/compatibility#timeouts-and-retries)).

## 3. Describe a first set of objects

Add the following to the same directory. It stores the messages whose `facility` field is `audit` in their own index set, kept for 20 indices:

```terraform
resource "graylog_index_set" "audit" {
  title       = "Audit logs"
  description = "Managed by Terraform"

  index_prefix   = "audit"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20
}

resource "graylog_stream" "audit" {
  title       = "Audit logs"
  description = "Managed by Terraform"

  index_set_id                       = graylog_index_set.audit.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = true
}

resource "graylog_stream_rule" "audit_facility" {
  stream_id = graylog_stream.audit.id

  field    = "facility"
  type     = 1 # exact match
  value    = "audit"
  inverted = false
}
```

## 4. Apply

```sh
terraform init    # or: tofu init
terraform plan
terraform apply
```

The plan lists three objects to create. After the apply, the stream appears under **Streams**, already running (`enabled` defaults to `true`). Run `terraform plan` again: it should report no changes. Any change made later in the Graylog web interface to these objects shows up in the next plan, and the next apply reverts it.

To remove them, run `terraform destroy`. An index set's indices are kept unless you set `delete_indices_on_destroy = true` on it.

## Next steps

- **Bring existing objects under Terraform:** every resource supports `terraform import` (or an `import` block), except `graylog_user_token`. The [README](https://github.com/didaurel/terraform-provider-graylog#importing-existing-objects) lists the import ID of each resource.
- **Manage passwords and other secrets:** see [Secrets](https://registry.terraform.io/providers/didaurel/graylog/latest/docs/guides/secrets), which explains what ends up in the state and what doesn't.
- **Look up objects you don't manage:** most resources have a data source of the same name, by ID or by title (for example `data "graylog_stream" "all" { title = "All messages" }`).
