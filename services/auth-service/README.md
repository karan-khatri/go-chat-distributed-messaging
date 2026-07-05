# Auth Service

**Port:** 8081  
**Database:** PostgreSQL (`auth_db`)

Owns user credentials and issues JWT tokens. It is the only service that writes passwords. All other services receive a `user_id` from the JWT and trust the gateway has validated the token.

## Startup sequence

1. Connects to PostgreSQL and runs `AutoMigrate` (creates/updates `users` and `refresh_tokens` tables).
2. Configures a connection pool (max open, max idle, lifetime).
3. Connects to MQTT broker.
4. Registers routes and starts the HTTP server.

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8081` | Listen port |
| `DB_HOST` | `localhost` | PostgreSQL host |
| `DB_PORT` | `5432` | PostgreSQL port |
| `DB_USER` | `postgres` | PostgreSQL user |
| `DB_PASSWORD` | `postgres` | PostgreSQL password |
| `DB_NAME` | `auth_db` | Database name |
| `JWT_SECRET` | `your-secret-key` | HMAC-SHA256 signing key |
| `JWT_EXPIRY` | `15m` | Access token lifetime |
| `REFRESH_TOKEN_EXPIRY` | `7d` | Refresh token lifetime |
| `MQTT_BROKER` | `tcp://localhost:1883` | MQTT broker address |
| `MQTT_CLIENT_ID` | `auth-service` | MQTT client identifier |

## API reference

All routes are prefixed with `/api/v1` (as proxied through the gateway: `/api/v1/auth/...`).

---

### `POST /api/v1/register`

Register a new user. Password must be at least 8 characters. Hashed with bcrypt.

**Request**
```json
{
  "email":    "alice@example.com",
  "password": "supersecret"
}
```

**Response `201 Created`**
```json
{
  "success": true,
  "data": {
    "user_id":    "550e8400-e29b-41d4-a716-446655440000",
    "email":      "alice@example.com",
    "created_at": "2026-06-23T10:00:00Z"
  }
}
```

**Errors:** `400 BAD_REQUEST` (validation), `409 CONFLICT` (email already registered)

---

### `POST /api/v1/login`

**Request**
```json
{
  "email":    "alice@example.com",
  "password": "supersecret"
}
```

**Response `200 OK`**
```json
{
  "success": true,
  "data": {
    "access_token":  "eyJhbGci...",
    "refresh_token": "eyJhbGci...",
    "token_type":    "Bearer",
    "expires_in":    9000,
    "user": {
      "id":    "550e8400-...",
      "email": "alice@example.com"
    }
  }
}
```

**Errors:** `401 UNAUTHORIZED` (wrong credentials)

---

### `POST /api/v1/refresh`

Exchange a valid refresh token for a new access token.

**Request**
```json
{ "refresh_token": "eyJhbGci..." }
```

**Response `200 OK`**
```json
{
  "success": true,
  "data": {
    "access_token": "eyJhbGci...",
    "token_type":   "Bearer",
    "expires_in":   9000
  }
}
```

---

### `POST /api/v1/logout`

Invalidates the refresh token (deletes from DB). The short-lived access token is not explicitly revoked — it expires naturally.

**Request**
```json
{ "refresh_token": "eyJhbGci..." }
```

**Response `200 OK`**
```json
{ "success": true, "data": { "message": "Logged out successfully" } }
```

---

### `POST /api/v1/verify`

Verify an email address using the token from the verification email.

**Request**
```json
{ "token": "<verification-token>" }
```

> **Note:** Email delivery is currently a stub. The token is generated and stored but no email is sent.

---

### `POST /api/v1/resend-verification`

**Request**
```json
{ "email": "alice@example.com" }
```

---

### `POST /api/v1/forgot-password`

Always returns `200` regardless of whether the email exists (prevents email enumeration).

**Request**
```json
{ "email": "alice@example.com" }
```

---

### `POST /api/v1/reset-password`

**Request**
```json
{
  "token":        "<reset-token>",
  "new_password": "newpassword123"
}
```

> **Note:** Email delivery is a stub. Reset tokens are generated but reset emails are not sent.

---

### `GET /api/v1/validate`

Used internally by the gateway and other services to verify a token. Pass the Bearer token in the `Authorization` header.

**Response `200 OK`**
```json
{
  "success": true,
  "data": {
    "user_id":     "550e8400-...",
    "email":       "alice@example.com",
    "is_verified": false,
    "is_active":   true
  }
}
```

---

### `GET /api/v1/me` *(protected)*

Returns the authenticated user's record.

**Response `200 OK`**
```json
{
  "success": true,
  "data": {
    "user_id":     "550e8400-...",
    "email":       "alice@example.com",
    "is_verified": false,
    "is_active":   true,
    "created_at":  "2026-06-23T10:00:00Z",
    "updated_at":  "2026-06-23T10:00:00Z"
  }
}
```

## MQTT events published

| Topic | Trigger | Payload `payload` field |
|-------|---------|------------------------|
| `auth/user/registered` | Successful registration | `{ "user_id": "uuid", "email": "..." }` |
| `auth/user/deleted` | Account deletion | `{ "user_id": "uuid" }` |

## Database schema

```sql
-- Auto-migrated by GORM on startup
CREATE TABLE users (
    id            UUID PRIMARY KEY,
    email         VARCHAR UNIQUE NOT NULL,
    password_hash VARCHAR NOT NULL,
    is_active     BOOLEAN DEFAULT true,
    is_verified   BOOLEAN DEFAULT false,
    created_at    TIMESTAMPTZ,
    updated_at    TIMESTAMPTZ
);

CREATE TABLE refresh_tokens (
    id         UUID PRIMARY KEY,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token      VARCHAR UNIQUE NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ
);
```

## JWT claims

```json
{
  "user_id": "550e8400-...",
  "email":   "alice@example.com",
  "exp":     1719133200
}
```

## Quick test

```bash
BASE=http://localhost:8080/api/v1/auth

# Register
curl -s -X POST $BASE/register \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"password123"}'

# Login
TOKEN=$(curl -s -X POST $BASE/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"password123"}' \
  | jq -r '.data.access_token')

echo "Token: $TOKEN"

# Get current user
curl -s $BASE/me -H "Authorization: Bearer $TOKEN" | jq
```
