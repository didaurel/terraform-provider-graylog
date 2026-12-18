data "graylog_user_token" "example" {
  user_id = graylog_user.example.id
  name    = "cronjob"
}

output "example_token_expires_at" {
  value = data.graylog_user_token.example.expires_at
}
