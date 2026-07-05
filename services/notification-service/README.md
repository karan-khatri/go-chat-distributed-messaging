# Notification Service

**Port:** 8084  
**Database:** none  
**External dependencies:** MQTT broker only

Subscribes to events from other services and triggers notifications. The service is intentionally lightweight — it has no persistent store and no Redis dependency. All notification delivery (push, email, SMS) is currently **stubbed**: each stub logs the intent with a `[STUB]` prefix so you can see the events flowing without needing a real delivery integration.

## Startup sequence

1. Connects to MQTT broker.
2. Creates `NotificationService` (stub implementations).
3. Creates `MQTTHandler` and subscribes to the three event topics.
4. Starts HTTP server (health check only — no user-facing REST routes yet).

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8084` | Listen port |
| `MQTT_BROKER` | `tcp://localhost:1883` | MQTT broker address |
| `MQTT_CLIENT_ID` | `notification-service` | MQTT client identifier |

## MQTT subscriptions

The service reacts to three topics. Each handler:
1. Unwraps the standard MQTT envelope (`event_id`, `timestamp`, `service`, `event_type`, `payload`).
2. Unmarshals the inner `payload` into the event-specific struct.
3. Calls the corresponding `NotificationService` method.

| Topic | Handler | What it would do (when implemented) |
|-------|---------|-------------------------------------|
| `chat/message/sent` | `HandleMessageSent` | Push/email to all conversation participants except the sender |
| `user/contact/requested` | `HandleContactRequested` | Notify the target user they have a new contact request |
| `user/contact/accepted` | `HandleContactAccepted` | Notify the requester that their request was accepted |

### Expected MQTT payloads

**`chat/message/sent`**
```json
{
  "event_id":   "uuid",
  "timestamp":  "2026-06-23T10:00:00Z",
  "service":    "chat-service",
  "event_type": "message.sent",
  "payload": {
    "conversation_id": "uuid",
    "message_id":      "uuid",
    "sender_id":       "uuid",
    "content":         "Hello!",
    "message_type":    "text"
  }
}
```

**`user/contact/requested`**
```json
{
  "payload": {
    "requester_id": "uuid",
    "target_id":    "uuid"
  }
}
```

**`user/contact/accepted`**
```json
{
  "payload": {
    "acceptor_id":  "uuid",
    "requester_id": "uuid"
  }
}
```

## HTTP endpoints

Currently the service only exposes a health check. The REST notification endpoints (listed below) are defined in the gateway router but the service does not implement them yet — they will return 404 until a handler is added.

```
GET /health   → { "status": "healthy", "service": "notification-service" }

# Not yet implemented (gateway routes them but service returns 404):
GET    /api/v1/notifications
POST   /api/v1/notifications/:id/read
PUT    /api/v1/notifications/preferences
DELETE /api/v1/notifications/:id
```

## What needs to be implemented

To turn the stubs into real notifications, replace the body of each method in `internal/service/notification_service.go`:

| Method | Recommended integration |
|--------|------------------------|
| `SendMessageNotification` | Firebase Cloud Messaging (FCM) for mobile push |
| `SendContactRequestNotification` | FCM or in-app WebSocket event |
| `SendContactAcceptedNotification` | FCM or in-app WebSocket event |

For email notifications (e.g. daily digests), add a `SendEmail` method and wire in SendGrid, Mailgun, or AWS SES.

For persistence (notification history, unread counts), add a PostgreSQL or Redis store and implement the REST handlers.

## Monitoring

To verify events are flowing correctly while stubs are in place:

```bash
# Watch raw MQTT traffic
docker exec -it chat-mosquitto mosquitto_sub -t '#' -v

# Watch notification service logs
docker logs -f chat-notification-service

# You should see [STUB] log lines like:
# [STUB] SendMessageNotification: sender=<uuid> conversation=<uuid>
# [STUB] SendContactRequestNotification: requester=<uuid> target=<uuid>
```
