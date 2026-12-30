-- Which alerts a player wants, and when. Without a row there are none. See "Alerts" in docs/design/gameplay.md.

-- +goose Up
CREATE TABLE alert_settings (
  user_id        uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  email_kinds    text[] NOT NULL DEFAULT '{}' CHECK (email_kinds <@ ARRAY['war', 'siege', 'insolvency', 'proposal']),
  browser_kinds  text[] NOT NULL DEFAULT '{}' CHECK (browser_kinds <@ ARRAY['war', 'siege', 'insolvency', 'proposal']),
  -- Minutes after midnight in the time zone of the player.
  quiet_from     smallint CHECK (quiet_from BETWEEN 0 AND 1439),
  quiet_until    smallint CHECK (quiet_until BETWEEN 0 AND 1439),
  time_zone      text NOT NULL,
  -- Secret. Whoever has it can only turn the emails off.
  stop_token     text NOT NULL UNIQUE CHECK (char_length(stop_token) >= 26),
  -- When emails were sent in the last 24 hours, for the limits.
  emailed_at     timestamptz[] NOT NULL DEFAULT '{}',
  CHECK ((quiet_from IS NULL) = (quiet_until IS NULL)),
  CHECK (quiet_from <> quiet_until)
);

-- What happened in a match up to this tick makes no email any more.
CREATE TABLE alert_marks (
  user_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  match_id  uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  tick      bigint NOT NULL CHECK (tick >= 0),
  PRIMARY KEY (user_id, match_id)
);
CREATE INDEX alert_marks_match_idx ON alert_marks (match_id);

-- +goose Down
DROP TABLE alert_marks, alert_settings;
