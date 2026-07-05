-- +goose Up
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE user_profiles (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    username VARCHAR NOT NULL,
    first_name VARCHAR NOT NULL,
    last_name VARCHAR NOT NULL,
    phone VARCHAR,
    date_of_birth TIMESTAMPTZ,
    avatar_url VARCHAR,
    bio VARCHAR(500),
    last_seen_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_profiles_user_id ON user_profiles (user_id);
CREATE UNIQUE INDEX idx_profiles_username ON user_profiles (username);
CREATE INDEX idx_profiles_phone ON user_profiles (phone);

CREATE TABLE user_settings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    notifications_enabled BOOLEAN NOT NULL DEFAULT true,
    email_notifications BOOLEAN NOT NULL DEFAULT true,
    push_notifications BOOLEAN NOT NULL DEFAULT true,
    message_sound_enabled BOOLEAN NOT NULL DEFAULT true,
    show_read_receipts BOOLEAN NOT NULL DEFAULT true,
    show_typing_indicator BOOLEAN NOT NULL DEFAULT true,
    show_online_status BOOLEAN NOT NULL DEFAULT true,
    show_last_seen BOOLEAN NOT NULL DEFAULT true,
    theme VARCHAR(20) NOT NULL DEFAULT 'light',
    language VARCHAR(10) NOT NULL DEFAULT 'en',
    timezone VARCHAR(50) NOT NULL DEFAULT 'UTC',
    message_preview_enabled BOOLEAN NOT NULL DEFAULT true,
    group_invites_enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_user_settings_user_id FOREIGN KEY (user_id) REFERENCES user_profiles (user_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_user_settings_user_id ON user_settings (user_id);

CREATE TABLE privacy_settings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    profile_visibility VARCHAR(20) NOT NULL DEFAULT 'everyone',
    last_seen_visibility VARCHAR(20) NOT NULL DEFAULT 'everyone',
    online_status_visibility VARCHAR(20) NOT NULL DEFAULT 'everyone',
    who_can_message_me VARCHAR(20) NOT NULL DEFAULT 'everyone',
    who_can_add_to_groups VARCHAR(20) NOT NULL DEFAULT 'everyone',
    read_receipts_enabled BOOLEAN NOT NULL DEFAULT true,
    blocked_users_only BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_privacy_settings_user_id FOREIGN KEY (user_id) REFERENCES user_profiles (user_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_privacy_settings_user_id ON privacy_settings (user_id);

CREATE TABLE contacts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    contact_id UUID NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_contacts_user_id FOREIGN KEY (user_id) REFERENCES user_profiles (user_id) ON DELETE CASCADE,
    CONSTRAINT fk_contacts_contact_id FOREIGN KEY (contact_id) REFERENCES user_profiles (user_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_user_contact ON contacts (user_id, contact_id);
CREATE INDEX idx_contacts_user_id ON contacts (user_id);
CREATE INDEX idx_contacts_contact_id ON contacts (contact_id);

-- +goose Down
DROP TABLE IF EXISTS contacts;
DROP TABLE IF EXISTS privacy_settings;
DROP TABLE IF EXISTS user_settings;
DROP TABLE IF EXISTS user_profiles;
