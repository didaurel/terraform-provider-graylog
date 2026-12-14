# Minimal, intentionally trivial example — this provider only manages the
# pipeline's title/description/source as opaque strings, it does not parse
# or validate Graylog's pipeline DSL itself, and Graylog does not validate
# that a referenced rule title actually exists (it just never matches if
# not). Referencing graylog_pipeline_rule.example.title below still gives
# Terraform a correct create/destroy ordering via normal interpolation.
resource "graylog_pipeline_rule" "example" {
  title = "example_rule"
  source = <<-EOT
    rule "example_rule"
    when
      true
    then
    end
  EOT
}

resource "graylog_pipeline" "example" {
  title       = "example_pipeline"
  description = "Runs example_rule on every message"

  source = <<-EOT
    pipeline "example_pipeline"
    stage 0 match either
    rule "${graylog_pipeline_rule.example.title}"
    end
  EOT
}
