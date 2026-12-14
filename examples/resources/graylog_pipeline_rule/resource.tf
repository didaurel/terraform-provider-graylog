# Minimal, intentionally trivial example — this provider only manages the
# rule's description/source as opaque strings, it does not validate or
# understand the Graylog Pipeline Rule Language (GRL) itself. "title" is
# Computed, derived by Graylog from the `rule "NAME"` line below — there is
# no separate title argument to set. Write real rule bodies (has_field(),
# set_field(), etc.) and verify them against your own Graylog instance (e.g.
# via the pipeline rule simulator in the UI) before managing them here — an
# invalid source is rejected at apply time with Graylog's own error details.
resource "graylog_pipeline_rule" "example" {
  description = "Always matches, does nothing"

  source = <<-EOT
    rule "example_rule"
    when
      true
    then
    end
  EOT
}
