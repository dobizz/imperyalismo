-- Marks the match in which a new player learns the game. It counts for nothing.
-- See docs/design/database.md.

-- +goose Up
ALTER TABLE matches
  ADD COLUMN is_tutorial boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT matches_tutorial_is_private CHECK (is_private OR NOT is_tutorial);

-- +goose Down
ALTER TABLE matches
  DROP CONSTRAINT matches_tutorial_is_private,
  DROP COLUMN is_tutorial;
