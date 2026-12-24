# Outputs are imported using their server-assigned ID.
# Graylog returns every field in clear, so the imported state holds the
# whole configuration, secrets included: declare the secret keys in
# secret_configuration and run apply right after the import.
terraform import graylog_output.example 6b205632afdc76f8059bf2d9
