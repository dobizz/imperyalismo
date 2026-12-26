-- The seat that won a finished match. It is empty if nobody did, and as long as the match goes on.
-- See docs/design/database.md.

-- +goose Up
ALTER TABLE matches ADD COLUMN winner_seat smallint CHECK (winner_seat BETWEEN 1 AND 16);

-- +goose Down
ALTER TABLE matches DROP COLUMN winner_seat;
