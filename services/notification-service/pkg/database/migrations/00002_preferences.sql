-- +goose Up
CREATE TABLE notification_preferences (
    user_id                         UUID PRIMARY KEY,
    message_notifications           BOOLEAN NOT NULL DEFAULT true,
    contact_request_notifications   BOOLEAN NOT NULL DEFAULT true,
    contact_accepted_notifications  BOOLEAN NOT NULL DEFAULT true,
    email_notifications             BOOLEAN NOT NULL DEFAULT false,
    updated_at                      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS notification_preferences;
