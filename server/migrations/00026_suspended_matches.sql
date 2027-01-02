-- Matches that no server can run, because they began with other rules or game data. ruleset_version and content_hash say which
-- server they need. See "Matches of other rules" in docs/design/architecture.md.

-- +goose Up
-- When a server found the match with no server to run it and could not take it. NULL as soon as one that fits takes it.
ALTER TABLE matches ADD COLUMN suspended_since timestamptz;
CREATE INDEX matches_suspended_idx ON matches (suspended_since) WHERE suspended_since IS NOT NULL;

-- +goose Down
DROP INDEX matches_suspended_idx;
ALTER TABLE matches DROP COLUMN suspended_since;
