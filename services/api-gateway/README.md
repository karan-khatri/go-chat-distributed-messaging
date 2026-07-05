# API Gateway

**Port:** 8080

Single entry point for all client traffic. Has no database and no business logic — it validates JWTs, injects request IDs, and reverse-proxies every request to the correct downstream service. WebSocket connections (for chat and presence) are tunnelled transparently.

## How it works

1. Requests arrive on `:8080`.
2. `RecoveryMiddleware` catches any panics.
3. `RequestIDMiddleware` reads `X-Request-ID` from the incoming request or generates a new UUID v4 and attaches it to the context.
4. For protected routes, `AuthMiddleware` validates the JWT and rejects with `401` if invalid.
5. The matched `ProxyHandler` forwards the full request (including path, headers, body, and `X-Request-ID`) to the configured service URL.
6. For WebSocket paths, the gateway performs a raw TCP tunnel upgrade rather than buffering the full request.

The gateway does **not** rewrite paths — every downstream service listens on the same path that the client sends.

## Graceful shutdown

The gateway uses `http.Server` with a 30-second shutdown timeout. On `SIGINT`/`SIGTERM` it stops accepting new connections and waits for in-flight requests to drain.

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | Listen port |
| `JWT_SECRET` | `your-secret-key` | HMAC-SHA256 secret — must match auth-service |
| `AUTH_SERVICE_URL` | `http://localhost:8081` | Auth service base URL |
| `USER_SERVICE_URL` | `http://localhost:8082` | User service base URL |
| `CHAT_SERVICE_URL` | `http://localhost:8083` | Chat service base URL |
| `NOTIFICATION_SERVICE_URL` | `http://localhost:8084` | Notification service base URL |
| `PRESENCE_SERVICE_URL` | `http://localhost:8085` | Presence service base URL |

## Route table

### Public routes (no authentication)

```
GET  /health

# Auth
POST /api/v1/auth/register
POST /api/v1/auth/login
POST /api/v1/auth/refresh
POST /api/v1/auth/logout
POST /api/v1/auth/verify
POST /api/v1/auth/resend-verification
POST /api/v1/auth/forgot-password
POST /api/v1/auth/reset-password
GET  /api/v1/auth/validate

# Public user lookup
GET  /api/v1/users/:username
GET  /api/v1/users/search?q=<query>&limit=<n>

# Avatar file serving
GET  /api/v1/uploads/avatars/:filename
```

### Protected routes (Bearer JWT required)

```
# Auth — current user info
GET  /api/v1/auth/me

# Profile
POST   /api/v1/profile
GET    /api/v1/profile
PUT    /api/v1/profile
POST   /api/v1/profile/avatar
DELETE /api/v1/profile/avatar

# Contacts
POST   /api/v1/contacts
GET    /api/v1/contacts
GET    /api/v1/contacts/pending
GET    /api/v1/contacts/sent
GET    /api/v1/contacts/blocked
POST   /api/v1/contacts/:id/accept
POST   /api/v1/contacts/:id/reject
DELETE /api/v1/contacts/:id
POST   /api/v1/contacts/:id/block
POST   /api/v1/contacts/:id/unblock

# Settings
GET  /api/v1/settings
PUT  /api/v1/settings
GET  /api/v1/settings/privacy
PUT  /api/v1/settings/privacy

# Conversations & messages
POST /api/v1/conversations
GET  /api/v1/conversations
GET  /api/v1/conversations/:id
GET  /api/v1/conversations/:id/messages
POST /api/v1/conversations/:id/messages
PUT  /api/v1/conversations/:id/read

# Notifications
GET    /api/v1/notifications
POST   /api/v1/notifications/:id/read
PUT    /api/v1/notifications/preferences
DELETE /api/v1/notifications/:id

# Presence (REST)
GET  /api/v1/presence/:id
POST /api/v1/presence/multiple
GET  /api/v1/presence/online/list
POST /api/v1/presence/status
POST /api/v1/presence/heartbeat

# WebSocket tunnels (JWT validated before upgrade)
GET  /api/v1/ws             → chat-service WebSocket
GET  /api/v1/ws/presence    → presence-service WebSocket
```

## Local dev

```bash
cd services/api-gateway && air
# or
make dev-gateway
```

Server timeouts: read 30s, write 60s, idle 120s.
