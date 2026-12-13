# Event notifications are imported using their server-assigned ID
terraform import graylog_event_notification.webhook 5f3759df1234567890abcdef

# The first "terraform plan" after import may show an in-place update
# to "config": an import has no .tf config to compare against yet, so
# it reads back every key this provider knows about for the
# notification's type, which can be more than your own .tf config
# actually sets. This is expected and safe — the next apply narrows
# "config" down to exactly what you wrote, with no data loss.
