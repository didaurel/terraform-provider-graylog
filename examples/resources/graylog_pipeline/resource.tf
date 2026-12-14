# Minimal, intentionally trivial example — this provider only manages the
# pipeline's description/source as opaque strings, it does not parse or
# validate Graylog's pipeline DSL itself, and Graylog does not validate that
# a referenced rule title actually exists (it just never matches if not).
# "title" on both resources below is Computed, derived by Graylog from the
# `rule "NAME"` / `pipeline "NAME"` line in source — there is no separate
# title argument to set. Referencing graylog_pipeline_rule.example.title
# still gives Terraform a correct create/destroy ordering via normal
# interpolation.
resource "graylog_pipeline_rule" "example" {
  source = <<-EOT
    rule "example_rule"
    when
      true
    then
    end
  EOT
}

resource "graylog_pipeline" "example" {
  description = "Runs example_rule on every message"

  source = <<-EOT
    pipeline "example_pipeline"
    stage 0 match either
    rule "${graylog_pipeline_rule.example.title}"
    end
  EOT
}
