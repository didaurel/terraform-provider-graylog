# Entity shares are imported using the entity's GRN, not an opaque ID
# (there is no separate ID — see the resource's own doc comment).
terraform import graylog_entity_share.example "grn::::stream:6b205632afdc76f8059bf2d9"
