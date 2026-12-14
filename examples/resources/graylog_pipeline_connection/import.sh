# Pipeline connections are imported using the stream's ID, not the
# connection document's own "id" (there's no lookup endpoint for that one)
terraform import graylog_pipeline_connection.example 6b202b92afdc76f8059bd862
