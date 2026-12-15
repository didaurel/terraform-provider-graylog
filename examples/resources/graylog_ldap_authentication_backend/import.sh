# LDAP authentication backends are imported using their server-assigned ID.
# system_user_password cannot be recovered from the API (write-only) —
# the first plan after import will show it changing from "" to your
# configured value, which is expected.
terraform import graylog_ldap_authentication_backend.example 6b205632afdc76f8059bf2d9
