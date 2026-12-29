-- Why the server paused a match by itself: its goods, money or debts did not add up after a tick. Only for operators, because
-- the details come from the whole hidden state. See docs/runbooks/paused-match.md.

-- +goose Up
CREATE TABLE match_pauses (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  match_id    uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  tick        bigint NOT NULL CHECK (tick > 0),
  details     jsonb NOT NULL,
  paused_at   timestamptz NOT NULL DEFAULT now(),
  resumed_at  timestamptz
);
CREATE INDEX match_pauses_match_idx ON match_pauses (match_id);
CREATE INDEX match_pauses_open_idx ON match_pauses (paused_at) WHERE resumed_at IS NULL;

-- +goose Down
DROP TABLE match_pauses;
