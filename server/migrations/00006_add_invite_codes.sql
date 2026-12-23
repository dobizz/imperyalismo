-- The code that lets a player into a private match.
-- See docs/design/database.md.

-- +goose Up
ALTER TABLE matches
  ADD COLUMN invite_code text CHECK (char_length(invite_code) >= 16),  -- secret; only the host may read it
  ADD CONSTRAINT matches_private_has_code CHECK (is_private = (invite_code IS NOT NULL));

-- +goose Down
ALTER TABLE matches
  DROP CONSTRAINT matches_private_has_code,
  DROP COLUMN invite_code;
