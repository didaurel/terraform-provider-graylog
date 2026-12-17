# LDAP authentication backends are imported using their server-assigned ID.
# system_user_password_wo is write-only and cannot be recovered from the
# API — system_user_password_set will correctly reflect whether a
# password is currently set, but the password itself must be re-applied
# (with system_user_password_wo_version set) for this resource to manage
# it going forward; until then, leaving it unset on an apply that changes
# anything else will CLEAR the existing password (see the resource's
# ModifyPlan warning).
terraform import graylog_ldap_authentication_backend.example 6b205632afdc76f8059bf2d9
