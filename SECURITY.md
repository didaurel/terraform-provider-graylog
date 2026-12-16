# Security Policy

## Supported Versions

This provider is pre-1.0 (`0.x`). Only the latest published version is
supported — there is no backport of fixes to older `0.x` releases.

## Reporting a Vulnerability

Please report security issues privately through
[GitHub Security Advisories](https://github.com/didaurel/terraform-provider-graylog/security/advisories/new)
for this repository, rather than opening a public issue. This lets a fix
land before the report (and any exploit details) become public.

Include, if relevant:

- The provider version and Graylog version involved.
- Steps to reproduce, or the configuration that triggers the issue.
- The potential impact (e.g. credential exposure, unintended API calls).

This is a single-maintainer, best-effort project — there is no fixed
response-time SLA, but reports will be acknowledged and triaged as soon as
possible.

## Scope

In scope: the provider's own code (`internal/client`, `internal/provider`)
and its release pipeline (GitHub Actions workflows, `.goreleaser.yml`).

Out of scope: vulnerabilities in Graylog itself (report those to the
[Graylog project](https://github.com/Graylog2/graylog2-server)), and
vulnerabilities in upstream Go dependencies (report those upstream; a
report here that a dependency bump would resolve is still welcome).
