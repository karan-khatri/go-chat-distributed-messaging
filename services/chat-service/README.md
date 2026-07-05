# Chat Service

**Port:** 8083  
**Database:** PostgreSQL (`chat_db`) + Redis (blocking cache)

Handles conversations, messages, and real-time delivery. When a message is sent it is persisted to PostgreSQL, broadcast to connected WebSocket clients, and announced on the `chat/message/sent` MQTT topic. Before persisting, a multi-layer blocking cache verifies that neither party has blocked the other.

## Startup sequence

1. Connects to PostgreSQL and runs `AutoMigrate`.
2. Connects to Redis (optional — service starts without it but blocking enforcement degrades to HTTP-only L3 checks).
3. Creates the `BlockingCache` (in-memory + Redis layers).
4. Connects to MQTT broker.
5. Subscribes to `user/contact/blocked` and `user/contact/unblocked`.
6. Starts the in-memory WebSocket hub goroutine.
7. Registers routes and starts the HTTP server.

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8083` | Listen port |
| `DB_HOST` | `localhost` | PostgreSQL host |
| `DB_PORT` | `5432` | PostgreSQL port |
| `DB_USER` | `postgres` | PostgreSQL user |
| `DB_PASSWORD` | `postgres` | PostgreSQL password |
| `DB_NAME` | `chat_db` | Database name |
| `JWT_SECRET` | `your-secret-key` | Must match auth-service |
| `MQTT_BROKER` | `tcp://localhost:1883` | MQTT broker address |
| `MQTT_CLIENT_ID` | `chat-service` | MQTT client identifier |
| `REDIS_HOST` | `localhost` | Redis host |
| `REDIS_PORT` | `6379` | Redis port |
| `REDIS_PASSWORD` | `` | Redis password |
| `USER_SERVICE_URL` | `http://localhost:8082` | L3 blocking fallback URL |

## API reference

All routes require `Authorization: Bearer <token>`.

---

### `GET /api/v1/ws`

Upgrade to a WebSocket connection. Authenticate by passing the JWT in the query string:

```
ws://localhost:8080/api/v1/ws?token=<jwt>
```

The server sends you real-time messages as JSON objects:

```json
{
  "type":            "message",
  "conversation_id": "uuid",
  "message_id":      "uuid",
  "sender_id":       "uuid",
  "content":         "Hello!",
  "message_type":    "text",
  "reply_to_id":     null,
  "created_at":      "2026-06-23T10:00:00Z"
}
```

You do not need to send anything over the WebSocket to receive messages — just connect and listen. Messages are delivered to all participants who are connected.

---

### `POST /api/v1/conversations`

Create a direct or group conversation.

**Direct conversation**
```json
{
  "type":         "direct",
  "recipient_id": "uuid-of-other-user"
}
```

**Group conversation**
```json
{
  "type":            "group",
  "name":            "Team Chat",
  "participant_ids": ["uuid1", "uuid2", "uuid3"]
}
```

**Response `201 Created`**
```json
{
  "success": true,
  "data": {
    "id":           "uuid",
    "type":         "direct",
    "name":         null,
    "created_by":   "uuid",
    "participants": [...],
    "created_at":   "..."
  }
}
```

**Errors:** `400` if `recipient_id` missing for direct, or `name`/`participant_ids` missing for group.

---

### `GET /api/v1/conversations`

List all conversations the authenticated user is a participant in. Ordered by most recent message.

**Response `200 OK`**
```json
{
  "success": true,
  "data": [
    {
      "id":             "uuid",
      "type":           "direct",
      "name":           null,
      "last_message":   { ... },
      "unread_count":   3,
      "participants":   [...],
      "created_at":     "..."
    }
  ]
}
```

---

### `GET /api/v1/conversations/:id`

Get a single conversation. Returns `403 FORBIDDEN` if the caller is not a participant.

---

### `GET /api/v1/conversations/:id/messages?limit=50&offset=0`

Retrieve message history. Default `limit` is 50, `offset` is 0. Returns `403` if not a participant.

**Response `200 OK`**
```json
{
  "success": true,
  "data": [
    {
      "id":              "uuid",
      "conversation_id": "uuid",
      "sender_id":       "uuid",
      "content":         "Hello!",
      "message_type":    "text",
      "reply_to_id":     null,
      "created_at":      "..."
    }
  ]
}
```

---

### `POST /api/v1/conversations/:id/messages`

Send a message. The service checks the blocking cache before persisting.

**Request**
```json
{
  "content":      "Hello!",
  "message_type": "text",
  "reply_to_id":  null
}
```

`message_type` must be one of: `text`, `image`, `file`, `audio`, `video`. Defaults to `text` if omitted.

**Response `201 Created`**
```json
{
  "success": true,
  "data": {
    "id":              "uuid",
    "conversation_id": "uuid",
    "sender_id":       "uuid",
    "content":         "Hello!",
    "message_type":    "text",
    "created_at":      "..."
  }
}
```

**Blocked error `403 FORBIDDEN`**
```json
{
  "error": {
    "code":    "FORBIDDEN",
    "message": "message cannot be sent - you are blocked by this user"
  }
}
```

After a successful send, the message is broadcast to all connected WebSocket clients in the conversation.

---

### `PUT /api/v1/conversations/:id/read`

Mark all messages in the conversation as read for the authenticated user. Returns `200` with `"Messages marked as read"`.

---

## Blocking cache

Blocking is enforced on every `SendMessage` call. The check traverses three layers:

```
SendMessage()
  │
  ├─► L1: In-memory sync.Map      hit < 100 ns    ~99.9% of checks
  │       (per chat-service instance)
  │
  ├─► L2: Redis                   hit 1–5 ms      ~0.09%
  │       key: block:<blocker>:<blocked>  TTL 24 h
  │
  └─► L3: HTTP GET /internal/blocks/check  ~50 ms   ~0.01%
          (user-service internal endpoint)
          → result is promoted to L1 + L2
```

When `user/contact/blocked` arrives from MQTT, the cache is populated in L1 + L2 immediately. When `user/contact/unblocked` arrives, both layers are invalidated. If Redis is unavailable at startup, only L1 + L3 are used.

## MQTT

**Subscribed:**

| Topic | Action |
|-------|--------|
| `user/contact/blocked` | Writes to L1 in-memory cache + L2 Redis |
| `user/contact/unblocked` | Removes from L1 + L2 |

**Published:**

| Topic | When | Key payload fields |
|-------|------|-------------------|
| `chat/message/sent` | Message persisted successfully | `conversation_id`, `message_id`, `sender_id`, `content`, `message_type` |

## Database schema

```sql
-- Auto-migrated on startup

CREATE TABLE conversations (
    id         UUID PRIMARY KEY,
    type       VARCHAR NOT NULL,   -- 'direct' or 'group'
    name       VARCHAR,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ
);

CREATE TABLE conversation_participants (
    id              UUID PRIMARY KEY,
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    user_id         UUID NOT NULL,
    joined_at       TIMESTAMPTZ,
    UNIQUE (conversation_id, user_id)
);

CREATE TABLE messages (
    id              UUID PRIMARY KEY,
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    sender_id       UUID NOT NULL,
    content         TEXT NOT NULL,
    message_type    VARCHAR DEFAULT 'text',
    attachment_url  VARCHAR,
    reply_to_id     UUID REFERENCES messages(id),
    created_at      TIMESTAMPTZ,
    updated_at      TIMESTAMPTZ,
    deleted_at      TIMESTAMPTZ   -- soft delete
);

CREATE TABLE message_status (
    id         UUID PRIMARY KEY,
    message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    user_id    UUID NOT NULL,
    status     VARCHAR NOT NULL,  -- sent | delivered | read
    timestamp  TIMESTAMPTZ,
    UNIQUE (message_id, user_id)
);
```

## Known limitations

- The WebSocket hub is **in-memory** — running multiple instances means connected clients are split across hubs. A client connected to instance A will not receive messages from a sender connected to instance B. Redis Pub/Sub fan-out is needed to fix this.

## Quick test

```bash
BASE=http://localhost:8080/api/v1
TOKEN_A="<alice-jwt>"
TOKEN_B="<bob-jwt>"
BOB_ID="<bob-user-uuid>"

# Create a direct conversation as Alice
CONV=$(curl -s -X POST $BASE/conversations \
  -H "Authorization: Bearer $TOKEN_A" \
  -H "Content-Type: application/json" \
  -d "{\"type\":\"direct\",\"recipient_id\":\"$BOB_ID\"}" \
  | jq -r '.data.id')

# Send a message
curl -s -X POST $BASE/conversations/$CONV/messages \
  -H "Authorization: Bearer $TOKEN_A" \
  -H "Content-Type: application/json" \
  -d '{"content":"Hi Bob!","message_type":"text"}'

# Get message history
curl -s "$BASE/conversations/$CONV/messages?limit=20" \
  -H "Authorization: Bearer $TOKEN_A" | jq

# Connect to WebSocket (requires wscat: npm i -g wscat)
wscat -c "ws://localhost:8080/api/v1/ws?token=$TOKEN_B"
```
