# User Service

**Port:** 8082  
**Database:** PostgreSQL (`user_db`) + local filesystem (`./uploads/avatars/`)

Manages everything about a user except their credentials. When auth-service publishes `auth/user/registered`, this service automatically creates a profile with default settings so every registered user is immediately searchable.

## Startup sequence

1. Connects to PostgreSQL and runs `AutoMigrate` (4 tables).
2. Configures connection pool.
3. Connects to Redis (optional — blocking cache degrades gracefully if unavailable).
4. Connects to MQTT broker.
5. Subscribes to `auth/user/registered` and `auth/user/deleted`.
6. Starts HTTP server.

## Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8082` | Listen port |
| `DB_HOST` | `localhost` | PostgreSQL host |
| `DB_PORT` | `5432` | PostgreSQL port |
| `DB_USER` | `postgres` | PostgreSQL user |
| `DB_PASSWORD` | `postgres` | PostgreSQL password |
| `DB_NAME` | `user_db` | Database name |
| `JWT_SECRET` | `your-secret-key` | Must match auth-service |
| `MQTT_BROKER` | `tcp://localhost:1883` | MQTT broker address |
| `MQTT_CLIENT_ID` | `user-service` | MQTT client identifier |
| `REDIS_HOST` | `localhost` | Redis host |
| `REDIS_PORT` | `6379` | Redis port |
| `REDIS_PASSWORD` | `` | Redis password (empty = no auth) |

## API reference

Routes are proxied by the gateway. No `/auth/` prefix here — the gateway strips nothing; it forwards the full path.

---

### Profile endpoints

#### `POST /api/v1/profile` *(protected)*

Create the user's profile. A profile stub is auto-created on registration, so this endpoint is used to fill in real details.

**Request**
```json
{
  "username":      "alicesmith",
  "first_name":    "Alice",
  "last_name":     "Smith",
  "phone":         "+1234567890",
  "date_of_birth": "1995-06-15",
  "bio":           "Software developer"
}
```

Validation: `username` 3–30 chars, `first_name`/`last_name` 2–50 chars, `bio` max 500 chars, `date_of_birth` format `YYYY-MM-DD`.

**Response `201 Created`**
```json
{
  "success": true,
  "data": {
    "id":         "...",
    "user_id":    "...",
    "username":   "alicesmith",
    "first_name": "Alice",
    "last_name":  "Smith",
    "bio":        "Software developer",
    "created_at": "..."
  }
}
```

---

#### `GET /api/v1/profile` *(protected)*

Returns the authenticated user's own profile.

---

#### `PUT /api/v1/profile` *(protected)*

Partial update — only fields sent are changed.

**Request** (all fields optional)
```json
{
  "username":   "newname",
  "first_name": "Alice",
  "bio":        "Updated bio"
}
```

---

#### `GET /api/v1/users/:username` *(public)*

Returns a public view of a profile by username.

---

#### `GET /api/v1/users/search?q=alice&limit=10` *(public)*

Full-text search across usernames and display names. Default limit 10, max 50.

---

### Avatar endpoints

#### `POST /api/v1/profile/avatar` *(protected)*

Upload an avatar image. Accepted formats: JPEG, PNG, GIF. Maximum file size: 5 MB.

**Request** — multipart/form-data with field `avatar`.

```bash
curl -X POST http://localhost:8080/api/v1/profile/avatar \
  -H "Authorization: Bearer $TOKEN" \
  -F "avatar=@photo.jpg"
```

On success, the profile's `avatar_url` is updated to `/api/v1/uploads/avatars/<uuid>.jpg`.

---

#### `DELETE /api/v1/profile/avatar` *(protected)*

Deletes the avatar file and clears `avatar_url`.

---

#### `GET /api/v1/uploads/avatars/:filename` *(public)*

Serves the avatar file directly. Responses include `Cache-Control` headers.

---

### Contact endpoints

Contacts use a bidirectional status model. When A sends a request to B:
- A gets a `pending` row with `ContactID = B`
- B gets a `pending` row with `ContactID = A`

Accepting flips both to `accepted`. Either side can remove or block.

#### `POST /api/v1/contacts` *(protected)*

Send a contact request. If B has already sent A a request, both are auto-accepted immediately.

**Request**
```json
{ "contact_id": "<target-user-uuid>" }
```

---

#### `GET /api/v1/contacts` *(protected)*

List all accepted contacts.

#### `GET /api/v1/contacts/pending` *(protected)*

List incoming pending contact requests.

#### `GET /api/v1/contacts/sent` *(protected)*

List outgoing pending contact requests.

#### `GET /api/v1/contacts/blocked` *(protected)*

List blocked users.

---

#### `POST /api/v1/contacts/:id/accept` *(protected)*

Accept an incoming contact request. `:id` is the contact relationship UUID (from the pending list, not the user UUID).

#### `POST /api/v1/contacts/:id/reject` *(protected)*

Reject and delete an incoming contact request.

#### `DELETE /api/v1/contacts/:id` *(protected)*

Remove an accepted contact (both sides).

---

#### `POST /api/v1/contacts/:id/block` *(protected)*

Block a user. This:
1. Deletes any existing contact row in both directions.
2. Creates a `blocked` contact entry.
3. Writes `block:<blocker>:<blocked>` to Redis (24 h TTL).
4. Publishes `user/contact/blocked` to MQTT (chat-service picks this up).

#### `POST /api/v1/contacts/:id/unblock` *(protected)*

Removes the block, deletes the Redis key, publishes `user/contact/unblocked`.

---

### Settings endpoints

#### `GET /api/v1/settings` *(protected)*

Returns notification, theme, language, and chat behaviour preferences.

#### `PUT /api/v1/settings` *(protected)*

**Request** (all fields optional)
```json
{
  "email_notifications":  true,
  "push_notifications":   true,
  "sound_enabled":        true,
  "theme":                "dark",
  "language":             "en",
  "timezone":             "UTC",
  "show_read_receipts":   true,
  "show_typing_indicator": true,
  "show_online_status":   true
}
```

#### `GET /api/v1/settings/privacy` *(protected)*

Returns privacy controls.

#### `PUT /api/v1/settings/privacy` *(protected)*

```json
{
  "profile_visibility":   "public",
  "who_can_message_me":   "everyone",
  "who_can_see_contacts": "contacts",
  "who_can_see_status":   "everyone"
}
```

---

### Internal endpoint (not exposed through gateway)

#### `GET /internal/blocks/check?blocker_id=<uuid>&blocked_id=<uuid>`

Used by chat-service as the L3 (HTTP fallback) blocking check when the Redis cache misses. Only reachable on the internal Docker network.

## MQTT events

**Subscribed:**

| Topic | What happens |
|-------|-------------|
| `auth/user/registered` | Creates `user_profiles` row (username = email prefix) + `user_settings` row + `privacy_settings` row |
| `auth/user/deleted` | Deletes profile and cascades to contacts and settings |

**Published:**

| Topic | When |
|-------|------|
| `user/contact/requested` | Contact request sent |
| `user/contact/accepted` | Contact request accepted |
| `user/contact/removed` | Contact removed |
| `user/contact/blocked` | User blocked |
| `user/contact/unblocked` | User unblocked |

## Database schema

```sql
-- Auto-migrated on startup

CREATE TABLE user_profiles (
    id            UUID PRIMARY KEY,
    user_id       UUID UNIQUE NOT NULL,   -- maps to auth_db.users.id
    username      VARCHAR UNIQUE NOT NULL,
    first_name    VARCHAR NOT NULL,
    last_name     VARCHAR NOT NULL,
    phone         VARCHAR,
    date_of_birth TIMESTAMPTZ,
    avatar_url    VARCHAR,
    bio           VARCHAR(500),
    last_seen_at  TIMESTAMPTZ,
    created_at    TIMESTAMPTZ,
    updated_at    TIMESTAMPTZ
);

CREATE TABLE contacts (
    id         UUID PRIMARY KEY,
    user_id    UUID NOT NULL,
    contact_id UUID NOT NULL,
    status     VARCHAR NOT NULL,          -- pending | accepted | blocked
    created_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ,
    UNIQUE (user_id, contact_id)          -- uniqueIndex prevents duplicate rows
);

CREATE TABLE user_settings (
    id                      UUID PRIMARY KEY,
    user_id                 UUID UNIQUE NOT NULL,
    email_notifications     BOOLEAN DEFAULT true,
    push_notifications      BOOLEAN DEFAULT true,
    sound_enabled           BOOLEAN DEFAULT true,
    theme                   VARCHAR DEFAULT 'light',
    language                VARCHAR DEFAULT 'en',
    timezone                VARCHAR DEFAULT 'UTC',
    show_read_receipts      BOOLEAN DEFAULT true,
    show_typing_indicator   BOOLEAN DEFAULT true,
    show_online_status      BOOLEAN DEFAULT true,
    created_at              TIMESTAMPTZ,
    updated_at              TIMESTAMPTZ
);

CREATE TABLE privacy_settings (
    id                      UUID PRIMARY KEY,
    user_id                 UUID UNIQUE NOT NULL,
    profile_visibility      VARCHAR DEFAULT 'public',
    who_can_message_me      VARCHAR DEFAULT 'everyone',
    who_can_see_contacts    VARCHAR DEFAULT 'contacts',
    who_can_see_status      VARCHAR DEFAULT 'everyone',
    created_at              TIMESTAMPTZ,
    updated_at              TIMESTAMPTZ
);
```

## Quick test

```bash
BASE=http://localhost:8080/api/v1

# Login first (or register + login)
TOKEN=$(curl -s -X POST $BASE/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"password123"}' \
  | jq -r '.data.access_token')

# Complete your profile
curl -s -X POST $BASE/profile \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"username":"alicesmith","first_name":"Alice","last_name":"Smith","bio":"Hello!"}'

# Search for users
curl -s "$BASE/users/search?q=alice&limit=5" | jq

# Get your own profile
curl -s $BASE/profile -H "Authorization: Bearer $TOKEN" | jq
```
