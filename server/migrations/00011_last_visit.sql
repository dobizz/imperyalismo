-- The last tick at which the player in a seat was connected, for the report of what happened since.
-- See docs/design/database.md.

-- +goose Up
ALTER TABLE match_seats ADD COLUMN last_seen_tick bigint CHECK (last_seen_tick >= 0);

-- +goose Down
ALTER TABLE match_seats DROP COLUMN last_seen_tick;
