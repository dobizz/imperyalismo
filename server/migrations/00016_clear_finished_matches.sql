-- What is kept for 90 days after the end of a match is removed then: commands, state hashes, snapshots and chat. The match
-- notes when nothing of it was left, so that the search for matches that still have some stays quick however many have ended.
-- See docs/design/database.md.

-- +goose Up
ALTER TABLE matches
  ADD COLUMN cleared_at timestamptz,
  ADD CONSTRAINT matches_cleared_check CHECK (cleared_at IS NULL OR (status = 'finished' AND finished_at IS NOT NULL));
CREATE INDEX matches_uncleared_idx ON matches (finished_at) WHERE status = 'finished' AND cleared_at IS NULL;

-- +goose Down
DROP INDEX matches_uncleared_idx;
ALTER TABLE matches
  DROP CONSTRAINT matches_cleared_check,
  DROP COLUMN cleared_at;
