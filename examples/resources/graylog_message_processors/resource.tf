# Run the pipelines before the message filter chain (extractors, static
# fields), and turn off the GeoIP resolver. The order must
# list every installed processor: the error lists them if it doesn't, and
# available_processors maps the names the web interface shows to class names.
resource "graylog_message_processors" "this" {
  processor_order = [
    "org.graylog.plugins.pipelineprocessor.processors.PipelineInterpreter",
    "org.graylog2.messageprocessors.MessageFilterChainProcessor",
    "org.graylog2.messageprocessors.StreamMatcherFilterProcessor",
    "org.graylog.plugins.map.geoip.processor.GeoIpProcessor",
    "org.graylog.aws.processors.instancelookup.AWSInstanceNameLookupProcessor",
  ]

  disabled_processors = [
    "org.graylog.plugins.map.geoip.processor.GeoIpProcessor",
  ]
}
