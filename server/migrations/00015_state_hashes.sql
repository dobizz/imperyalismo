-- The hash of the state of a match every 300 ticks. Unlike those of match_snapshots they stay when the snapshots go.
-- They come from the whole hidden state, so they are secret. See docs/design/database.md.

-- +goose Up
CREATE TABLE match_state_hashes (
  match_id         uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  tick             bigint NOT NULL CHECK (tick >= 0),
  last_seq         bigint NOT NULL,
  ruleset_version  text NOT NULL,
  state_hash       bytea NOT NULL,
  PRIMARY KEY (match_id, tick)
);

-- +goose Down
DROP TABLE match_state_hashes;
