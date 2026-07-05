# Chat App

A real-time chat application built with Go microservices. Services communicate synchronously over HTTP (via the API gateway) and asynchronously over MQTT (Eclipse Mosquitto). Redis handles caching and presence state. PostgreSQL is the persistent store for auth, user, and chat data.

## Services at a glance

| Service | Port | Store | Role |
|---------|------|-------|------|
| [api-gateway](services/api-gateway/README.md) | 8080 | — | JWT auth + reverse proxy |
| [auth-service](services/auth-service/README.md) | 8081 | PostgreSQL `auth_db` | Registration, login, tokens |
| [user-service](services/user-service/README.md) | 8082 | PostgreSQL `user_db` + disk | Profiles, contacts, settings, avatars |
| [chat-service](services/chat-service/README.md) | 8083 | PostgreSQL `chat_db` + Redis | Conversations, messages, WebSocket hub |
| [notification-service](services/notification-service/README.md) | 8084 | — | MQTT subscriber (notifications stubbed) |
| [presence-service](services/presence-service/README.md) | 8085 | Redis | Online status, WebSocket hub |

## Architecture overview

```
                        ┌─────────┐
      Clients ─────────►│   API   │  :8080
      (HTTP / WS)       │ Gateway │
                        └────┬────┘
                             │  HTTP reverse-proxy
          ┌──────────────────┼──────────────────┐
          │                  │                  │
     :8081│             :8082│             :8083│ ...
    ┌─────┴─────┐    ┌───────┴──────┐    ┌──────┴──────┐
    │   auth    │    │     user     │    │     chat    │
    │  service  │    │   service    │    │   service   │
    └─────┬─────┘    └──────┬───────┘    └─────┬───────┘
          │                 │                  │
          └────────┬────────┘                  │
                   │    MQTT (Mosquitto)       │
                   └───────────────────────────┘
                               │
                 ┌─────────────┴──────────────┐
                 │                            │
         ┌───────┴────────┐        ┌──────────┴────────┐
         │  notification  │        │     presence      │
         │    service     │        │      service      │
         └────────────────┘        └───────────────────┘
```

**Every service exposes `GET /health`** and runs independently — if one crashes, the others keep serving.

## MQTT event bus

All events use a standard envelope so subscribers can reliably unwrap payloads:

```json
{
  "event_id":   "<uuid-v4>",
  "timestamp":  "2026-06-23T10:00:00Z",
  "service":    "auth-service",
  "event_type": "user.registered",
  "payload":    { ... event-specific fields ... }
}
```

### Topic map

| Topic | Published by | Consumed by |
|-------|-------------|-------------|
| `auth/user/registered` | auth-service | user-service |
| `auth/user/deleted` | auth-service | user-service |
| `user/contact/requested` | user-service | notification-service |
| `user/contact/accepted` | user-service | notification-service |
| `user/contact/blocked` | user-service | chat-service |
| `user/contact/unblocked` | user-service | chat-service |
| `chat/message/sent` | chat-service | notification-service |
| `presence/status/changed` | presence-service | — |

## Error response format

Every service returns errors in the same shape:

```json
{
  "error": {
    "code":    "UNAUTHORIZED",
    "message": "Invalid or expired token",
    "details": "optional extra info"
  }
}
```

Common codes: `BAD_REQUEST` (400), `UNAUTHORIZED` (401), `FORBIDDEN` (403), `NOT_FOUND` (404), `CONFLICT` (409), `INTERNAL_SERVER_ERROR` (500).

## Running the stack

### Option 1 — Docker Compose (full stack, easiest)

```bash
# Build images and start everything (attached)
make run

# Start in background
make run-detached

# Tail all logs
make logs

# Stop
make stop

# Stop + delete volumes (wipes all data)
make clean
```

### Option 2 — Local hot-reload (for development)

Requires [air](https://github.com/air-verse/air) (`make install-tools`) and Go 1.22.

```bash
# Step 1: start infrastructure (Postgres, Redis, Mosquitto) in Docker
make dev-infra

# Step 2: start each service individually in separate terminals
make dev-gateway
make dev-auth
make dev-user
make dev-chat
make dev-notification
make dev-presence

# Or start all 6 at once (Ctrl-C stops all)
make dev-all
```

### Useful Make targets

```
make help            Show all targets
make build           Compile all services to services/<name>/bin/<name>
make test            go test ./... for every service
make lint            golangci-lint run ./...
make logs-infra      Tail only Postgres/Redis/Mosquitto logs
make ps              Show Docker container status
make install-tools   Install air and golangci-lint
```

## Project layout

```
chat-app/
├── services/
│   ├── api-gateway/          Entry point — routing + JWT middleware
│   ├── auth-service/         Auth logic, token management
│   ├── user-service/         Profiles, contacts, settings, avatars
│   ├── chat-service/         Conversations, messages, WebSocket hub
│   ├── notification-service/ MQTT subscriber for notifications
│   └── presence-service/     Online status + WebSocket hub
├── shared/                   Common middleware, utilities, config loader
├── deployments/
│   └── mosquitto/            Mosquitto broker config
├── scripts/                  DB migration script
├── docker-compose.yml
└── Makefile
```

Each service is a self-contained Go module. The `shared/` module is pulled in via a `replace` directive in each service's `go.mod`.

## Environment variables

Config is read from environment variables with sensible defaults. See each service's README for the full list. The key cross-service variables are:

| Variable | Used by | Description |
|----------|---------|-------------|
| `JWT_SECRET` | gateway, auth, user, chat, presence | Must be identical across all services |
| `MQTT_BROKER` | all services | e.g. `tcp://mosquitto:1883` |
| `REDIS_HOST/PORT` | user, chat, presence | Redis connection |

## Shared middleware

All services apply these middlewares (from `shared/middleware`):

- **RecoveryMiddleware** — catches panics, returns 500
- **RequestIDMiddleware** — reads or generates `X-Request-ID` UUID, stored in context
- **LoggerMiddleware** — structured JSON logs per request (method, path, status, latency, request_id)
- **CORSMiddleware** — permissive CORS for development
- **AuthMiddleware** — validates JWT and injects `user_id` + `email` into Gin context

## Tech stack

| Layer | Technology |
|-------|-----------|
| Language | Go 1.22 |
| HTTP framework | [Gin](https://gin-gonic.com/) |
| ORM | [GORM](https://gorm.io/) |
| Message broker | [Eclipse Mosquitto](https://mosquitto.org/) (MQTT v3.1.1) |
| MQTT client | [paho.mqtt.golang](https://github.com/eclipse/paho.mqtt.golang) |
| Primary DB | PostgreSQL 15 |
| Cache / presence | Redis 7 |
| WebSocket | [gorilla/websocket](https://github.com/gorilla/websocket) |
| JWT | [golang-jwt/jwt v5](https://github.com/golang-jwt/jwt) |
| Logging | [logrus](https://github.com/sirupsen/logrus) |
| UUID | [google/uuid](https://github.com/google/uuid) |
| Hot reload | [air](https://github.com/air-verse/air) |
| Containers | Docker + Docker Compose v2 |
