-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_profiles_first_name_trgm ON user_profiles USING GIN (first_name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_profiles_last_name_trgm ON user_profiles USING GIN (last_name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_profiles_username_trgm ON user_profiles USING GIN (username gin_trgm_ops);

-- +goose Down
DROP INDEX IF EXISTS idx_profiles_last_name_trgm;
DROP INDEX IF EXISTS idx_profiles_first_name_trgm;
DROP INDEX IF EXISTS idx_profiles_username_trgm;
