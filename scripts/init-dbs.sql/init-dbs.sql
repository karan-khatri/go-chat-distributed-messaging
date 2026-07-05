-- Creates all per-service databases on first Postgres startup.
-- Goose migrations inside each service handle schema setup.
CREATE DATABASE auth_db;
CREATE DATABASE user_db;
CREATE DATABASE chat_db;
CREATE DATABASE notification_db;
