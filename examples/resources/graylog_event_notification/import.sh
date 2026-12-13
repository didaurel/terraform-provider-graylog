# Event notifications are imported using their server-assigned ID
terraform import graylog_event_notification.webhook 5f3759df1234567890abcdef

# The first "terraform plan" after import may show an in-place update
# to "config": an import has no .tf config to compare against yet, so
# it reads back every key this provider knows about for the
# notification's type, which can be more than your own .tf config
# actually sets. This is expected — but it is NOT data-loss-free: that
# next apply resets every key not in your .tf to Graylog's own default
# (e.g. a custom body_template set through the Graylog UI), and clears
# any secret (basic_auth, ...) not provided in secret_config — Graylog
# wipes an omitted secret on update rather than preserving it. Copy
# whatever you want to keep into your .tf (and secret_config) before
# applying — ModifyPlan warns about the secret case specifically, via
# secret_keys_set.
