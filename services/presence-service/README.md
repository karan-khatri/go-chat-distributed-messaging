# Presence Service

**Port:** 8085  
**Database:** Redis only (no PostgreSQL)

Tracks user online/offline status in Redis and broadcasts changes to all connected WebSocket clients. When a client connects, the user is marked online. When the connection drops (or on `SIGINT`/`SIGTERM`), the user is marked offline immediately via a disconnect callback.

## Startup sequence

1. Connects to Redis (fatal if unavailable — Redis is required, not optional).
2. Connects to MQTT broker.
3. Creates a `PresenceRepository` backed by Redis.
4. Creates a `PresenceService`.
5. Creates the WebSocket hub with an `OnDisconnect` callback that marks the user offline.
6. Starts the hub goroutine.
7. Starts HTTP server.

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8085` | Listen port |
| `JWT_SECRET` | `your-secret-key` | Must match auth-service |
| `MQTT_BROKER` | `tcp://localhost:1883` | MQTT broker address |
| `MQTT_CLIENT_ID` | `presence-service` | MQTT client identifier |
| `REDIS_HOST` | `localhost` | Redis host |
| `REDIS_PORT` | `6379` | Redis port |
| `REDIS_PASSWORD` | `` | Redis password (empty = no auth) |

## Redis data model

```
Key:   presence:<user-uuid>
Value: JSON object (see below)
TTL:   5 minutes (refreshed on every heartbeat)
```

**Stored value**
```json
{
  "user_id":        "uuid",
  "status":         "online",
  "custom_message": "In a meeting",
  "last_seen":      "2026-06-23T10:00:00Z"
}
```

When the TTL expires and no heartbeat has been received, the key is automatically removed by Redis — the user is considered offline without any explicit logout.

## API reference

---

### WebSocket — `GET /api/v1/ws/presence` *(protected)*

Upgrade to a WebSocket connection for real-time presence updates.

```
ws://localhost:8080/api/v1/ws/presence?token=<jwt>
```

On connect:
- User is registered in the hub.
- `SetPresence(userID, "online")` is called, updating Redis and publishing `presence/status/changed`.

On disconnect (any reason — tab close, network drop, server restart):
- `SetPresence(userID, "offline")` is called immediately via the hub's `OnDisconnect` callback.

**Messages received from the server** — presence update broadcast:
```json
{
  "type":           "presence_update",
  "user_id":        "uuid",
  "status":         "online",
  "custom_message": "",
  "last_seen":      "2026-06-23T10:05:00Z"
}
```

---

### `POST /api/v1/presence/heartbeat` *(protected)*

Refreshes the Redis TTL so the user stays marked online. Call this every 2–3 minutes from the client when no WebSocket connection is open (e.g. a mobile app in the background).

**Response `200 OK`**
```json
{ "success": true, "message": "Heartbeat updated" }
```

---

### `POST /api/v1/presence/status` *(protected)*

Manually set your status and an optional custom message.

**Request**
```json
{
  "status":         "away",
  "custom_message": "Back in 10 min"
}
```

Valid statuses: `online`, `away`, `busy`, `offline`.  
`custom_message` max 256 characters.

**Response `200 OK`**
```json
{ "success": true, "message": "Status updated" }
```

---

### `GET /api/v1/presence/:id` *(public)*

Get the presence record for one user.

**Response `200 OK`**
```json
{
  "success": true,
  "data": {
    "user_id":        "uuid",
    "status":         "online",
    "custom_message": "",
    "last_seen":      "2026-06-23T10:05:00Z"
  }
}
```

Returns the stored Redis object, or `{ "status": "offline" }` if no key exists.

---

### `POST /api/v1/presence/multiple` *(public)*

Batch lookup — up to 100 user IDs per request.

**Request**
```json
{ "user_ids": ["uuid1", "uuid2", "uuid3"] }
```

**Response `200 OK`**
```json
{
  "success": true,
  "data": [
    { "user_id": "uuid1", "status": "online",  "last_seen": "..." },
    { "user_id": "uuid2", "status": "offline", "last_seen": "..." }
  ],
  "count": 2
}
```

Invalid UUIDs in the list are silently skipped.

---

### `GET /api/v1/presence/online/list` *(public)*

Returns all users currently online (all Redis keys matching `presence:*` with status `online`).

**Response `200 OK`**
```json
{
  "success": true,
  "data": {
    "online_users": ["uuid1", "uuid2"],
    "count": 2
  }
}
```

---

## MQTT events published

| Topic | When | Payload `payload` field |
|-------|------|------------------------|
| `presence/status/changed` | `SetPresence` is called (connect, disconnect, heartbeat, manual set) | `{ "user_id": "uuid", "status": "online", "last_seen": "..." }` |

## WebSocket hub

The hub is an in-memory goroutine that manages connected clients. It uses three channels:

```
Register   chan *Client  — new connection
Unregister chan *Client  — connection closed
Broadcast  chan Message  — send to specific user(s)
```

When `Broadcast` receives a message with a `UserID`, it finds all connections for that user and writes to them.

### Disconnect handling

The `OnDisconnect` callback is set before the hub starts:
```go
hub.OnDisconnect = func(userID uuid.UUID) {
    presenceService.SetPresence(userID, PresenceStatusOffline, "")
}
```

This means the Redis key is updated (and MQTT published) immediately when any client disconnects, not when the TTL expires.

## Known limitations

- **Single-instance only.** The hub is in-memory, so clients connected to different instances of the presence service cannot receive each other's updates. Horizontal scaling requires replacing the in-memory hub with a Redis Pub/Sub fan-out layer.
- **No authentication on public endpoints.** `GET /presence/:id`, `POST /presence/multiple`, and `GET /presence/online/list` are publicly accessible without a token. Add auth middleware if presence data should be private.

## Quick test

```bash
BASE=http://localhost:8080/api/v1
TOKEN="<your-jwt>"
USER_ID="<your-user-uuid>"

# Get presence for a user
curl -s $BASE/presence/$USER_ID | jq

# Manually set status to 'away'
curl -s -X POST $BASE/presence/status \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"status":"away","custom_message":"Be right back"}'

# Send heartbeat
curl -s -X POST $BASE/presence/heartbeat \
  -H "Authorization: Bearer $TOKEN"

# Connect via WebSocket (requires wscat)
wscat -c "ws://localhost:8080/api/v1/ws/presence?token=$TOKEN"

# Batch lookup
curl -s -X POST $BASE/presence/multiple \
  -H "Content-Type: application/json" \
  -d "{\"user_ids\":[\"$USER_ID\"]}" | jq
```
