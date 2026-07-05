-- +goose Up
CREATE UNIQUE INDEX IF NOT EXISTS idx_participants_conv_user ON participants (conversation_id, user_id);

-- +goose Down
DROP INDEX IF EXISTS idx_participants_conv_user;
