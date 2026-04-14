ghz --insecure \
  --proto api/proto/notification/v1/notification.proto \
  --call notification.v1.NotificationService.SendNotification \
  -d @payload.json \
  -c 100 -n 10000 \
  -m '{"Authorization": "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJiaXpfaWQiOjEyMywiZXhwIjoxNzc1ODk0NTM4LCJpYXQiOjE3NzU4MDgxMzgsImlzcyI6Im5vdGlmaWNhdGlvbi1wbGF0Zm9ybSJ9.kHn9Lsn4_6BLJtxkG0iF5v6rEx663J8n2_IBxgdaZ88"}' \
  127.0.0.1:9002



ghz --insecure --proto api/proto/notification/v1/notification.proto --call notification.v1.NotificationService.SendNotificationAsync -d @payload.json -c 500 -n 50000 -m '{"Authorization": "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJiaXpfaWQiOjEyMywiZXhwIjoxNzc1ODk0NTM4LCJpYXQiOjE3NzU4MDgxMzgsImlzcyI6Im5vdGlmaWNhdGlvbi1wbGF0Zm9ybSJ9.kHn9Lsn4_6BLJtxkG0iF5v6rEx663J8n2_IBxgdaZ88"}' 127.0.0.1:9002