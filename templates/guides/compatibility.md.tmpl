---
page_title: "Compatibility"
subcategory: ""
description: |-
  Tested Graylog, Terraform and OpenTofu versions, and how to tune timeouts for a slow instance.
---

# Compatibility

## Tested versions

Every change runs the full acceptance suite against a real Graylog, on each of these combinations. It covers every resource and data source (create, update, import, delete), and changes made outside Terraform for streams, index sets, pipelines and lookup tables, caches and adapters.

| | Terraform (latest) | OpenTofu (latest) |
|---|---|---|
| **Graylog 7.2** (7.2.3) | ✓ | ✓ |
| **Graylog 7.1** (7.1.13) | ✓ | ✓ |

- **Terraform or OpenTofu:** 1.11 or later. Write-only arguments, used for every secret (see [Secrets](https://registry.terraform.io/providers/didaurel/graylog/latest/docs/guides/secrets)), need 1.11. The provider speaks plugin protocol 6.
- **Graylog:** other versions may work, but aren't tested. Graylog Open is enough: the provider only uses its features, none of Graylog Operations or Security.

## Timeouts and retries

Each API request has a timeout, 30 seconds by default. A request that fails in a way a later attempt can fix is retried up to 3 times, after a random delay that grows with each attempt (at most 5 seconds, or what Graylog's `Retry-After` header asks for, up to 30 seconds):

| Failure | Retried for |
|---|---|
| 429 Too Many Requests | every request |
| 503 Service Unavailable | every request but creations (POST) |
| 500, 502, 504 | reads (GET) |
| timeout, refused or reset connection | reads (GET) |

A write (POST, PUT, DELETE) is only retried when that is safe: a 429 means Graylog rejected it before processing it, and repeating a PUT or DELETE after a 503 has no extra effect. A creation that failed otherwise isn't retried, since it might have been applied already, and a retry would create a duplicate. Nothing is retried once Terraform cancels the operation (for example with Ctrl-C).

### Slow instances

Under load, Graylog can take several seconds to answer some reads. A plan reads every object, in parallel (10 at a time by default), so a slow instance mostly shows up during plans: a read that exceeds the timeout is retried, then fails the plan once its retries run out. If that happens:

- **Raise `timeout`.** It applies to each attempt, so on an instance that stops answering, a read can take up to 4 times `timeout`, plus the delays, before failing.

  ```terraform
  provider "graylog" {
    timeout = 60 # seconds, or GRAYLOG_TIMEOUT=60
  }
  ```

- **Lower the parallelism:** `terraform plan -parallelism=4` (or `tofu plan`) sends fewer requests at once.

The provider logs each retry as a warning, with the request and the delay. Run with `TF_LOG=WARN` (or `TF_LOG_PROVIDER=WARN`) to see them.
