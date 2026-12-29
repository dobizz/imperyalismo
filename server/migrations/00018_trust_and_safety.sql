-- Signs of cheating for a person to look into, and what that person needs: reports, sanctions and a record of what was done.
-- Only for operators. The server writes only cheat_signals so far, see package anticheat and docs/design/anti-cheat.md.

-- +goose Up
CREATE TABLE cheat_signals (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  match_id    uuid REFERENCES matches (id) ON DELETE SET NULL,
  kind        text NOT NULL,
  weight      smallint NOT NULL CHECK (weight BETWEEN 1 AND 100),
  evidence    jsonb NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cheat_signals_user_idx ON cheat_signals (user_id, created_at DESC);

CREATE TABLE player_reports (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  reporter_id  uuid REFERENCES users (id) ON DELETE SET NULL,
  reported_id  uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  match_id     uuid REFERENCES matches (id) ON DELETE SET NULL,
  reason       text NOT NULL CHECK (reason IN ('cheating', 'abuse', 'name', 'other')),
  details      text CHECK (char_length(details) <= 2000),
  status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'actioned', 'dismissed')),
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX player_reports_open_idx ON player_reports (created_at) WHERE status = 'open';
CREATE INDEX player_reports_match_idx ON player_reports (match_id) WHERE status = 'open';

CREATE TABLE sanctions (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  kind        text NOT NULL CHECK (kind IN ('warning', 'unranked', 'chat_mute', 'suspension', 'ban')),
  reason      text NOT NULL,
  issued_by   uuid REFERENCES users (id) ON DELETE SET NULL,
  starts_at   timestamptz NOT NULL DEFAULT now(),
  ends_at     timestamptz,
  lifted_at   timestamptz
);
CREATE INDEX sanctions_user_idx ON sanctions (user_id);

CREATE TABLE audit_events (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  actor_id    uuid REFERENCES users (id) ON DELETE SET NULL,
  action      text NOT NULL,
  target      text NOT NULL,
  details     jsonb NOT NULL DEFAULT '{}',
  created_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE audit_events, sanctions, player_reports, cheat_signals;
