# Event definitions are imported using their server-assigned ID
terraform import graylog_event_definition.example 5f3759df1234567890abcdef

# The first "terraform plan" after import may show an in-place update
# to "configuration": an import has no .tf config to compare against yet, so
# it reads back every key this provider knows about for the
# definition's type, which can be more than your own .tf config
# actually sets. This is expected — but it is NOT data-loss-free: that
# next apply resets every key not in your .tf to Graylog's own default
# (e.g. a cron schedule or a series/condition set through the Graylog
# UI). Copy whatever you want to keep into your .tf before applying.
