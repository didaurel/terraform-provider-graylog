# dev/

A small configuration for trying the provider by hand, from this working copy, before a release. It is not an example to copy: those live in [`examples/`](../examples), which `make docs` renders into the documentation.

It uses the `local/graylog` source address, the one `make install` installs to (`~/.terraform.d/plugins/`), so it never picks up the registry's `didaurel/graylog`:

```sh
make install
cd dev
tofu init        # or terraform init; again after each make install
tofu plan
```

The credentials come from variables (`graylog_endpoint`, `graylog_auth_type`, `graylog_username` / `graylog_password` or `graylog_token`, `jdoe_password`). Pass them through `TF_VAR_*` environment variables or an untracked `*.auto.tfvars` file, never by editing these files. Point it at a disposable Graylog, such as the [`testacc/`](../testacc/docker-compose.yml) stack: `apply` creates roles and a user.
