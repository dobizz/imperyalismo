-- Who has left a match after its start, and can never come back to it. And from which tick a seat belongs to a player
-- who took it over from a bot, who must not be told of what happened before.
-- See docs/design/database.md.

-- +goose Up
CREATE TABLE match_departures (
  match_id   uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  left_tick  bigint NOT NULL CHECK (left_tick >= 0),
  left_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (match_id, user_id)
);
CREATE INDEX match_departures_user_idx ON match_departures (user_id);

ALTER TABLE match_seats ADD COLUMN joined_tick bigint CHECK (joined_tick >= 0);

-- +goose Down
ALTER TABLE match_seats DROP COLUMN joined_tick;
DROP TABLE match_departures;
