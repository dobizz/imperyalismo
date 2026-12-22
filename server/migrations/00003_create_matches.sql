-- Matches, seats, the command log, snapshots, results and chat.
-- See docs/design/database.md.

-- +goose Up
CREATE TABLE matches (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  name             text NOT NULL CHECK (char_length(name) BETWEEN 3 AND 60),
  host_user_id     uuid REFERENCES users (id) ON DELETE SET NULL,
  status           text NOT NULL DEFAULT 'lobby'
                   CHECK (status IN ('lobby', 'starting', 'running', 'paused', 'finished', 'cancelled')),
  duration_days    smallint CHECK (duration_days IN (7, 14, 30)),  -- NULL means infinite
  max_seats        smallint NOT NULL DEFAULT 16 CHECK (max_seats BETWEEN 2 AND 16),
  is_private       boolean NOT NULL DEFAULT false,
  ruleset_version  text NOT NULL,
  content_hash     bytea NOT NULL,
  seed             bytea NOT NULL CHECK (octet_length(seed) >= 16),  -- secret until finished; write 32 random bytes
  current_tick     bigint NOT NULL DEFAULT 0 CHECK (current_tick >= 0),
  end_tick         bigint CHECK (end_tick > 0),
  created_at       timestamptz NOT NULL DEFAULT now(),
  started_at       timestamptz,
  finished_at      timestamptz,
  CHECK ((duration_days IS NULL) = (end_tick IS NULL))
);
CREATE INDEX matches_status_idx ON matches (status, created_at DESC);

CREATE TABLE match_seats (
  match_id        uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  seat_no         smallint NOT NULL CHECK (seat_no BETWEEN 1 AND 16),
  user_id         uuid REFERENCES users (id) ON DELETE SET NULL,
  controller      text NOT NULL CHECK (controller IN ('human', 'bot')),
  bot_level       text CHECK (bot_level IN ('easy', 'medium', 'hard', 'insane')),
  nation_key      text,                                            -- NULL until picked or assigned
  picked          boolean NOT NULL DEFAULT false,                  -- true for a premium reservation
  joined_at       timestamptz NOT NULL DEFAULT now(),
  eliminated_tick bigint,
  elimination     text CHECK (elimination IN ('military', 'economic', 'diplomatic', 'resigned')),
  PRIMARY KEY (match_id, seat_no),
  UNIQUE (match_id, nation_key),                                   -- first come, first served
  UNIQUE (match_id, user_id),                                      -- one seat per account
  CHECK ((controller = 'bot') = (bot_level IS NOT NULL)),
  CHECK (NOT picked OR nation_key IS NOT NULL),
  CHECK ((eliminated_tick IS NULL) = (elimination IS NULL))
);
CREATE INDEX match_seats_user_idx ON match_seats (user_id);

CREATE TABLE match_leases (
  match_id       uuid PRIMARY KEY REFERENCES matches (id) ON DELETE CASCADE,
  owner          text NOT NULL,
  fencing_token  bigint NOT NULL,
  expires_at     timestamptz NOT NULL
);

CREATE TABLE match_commands (
  match_id           uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  seq                bigint NOT NULL,                              -- total order in the match
  tick               bigint NOT NULL,
  seat_no            smallint NOT NULL,
  source             text NOT NULL CHECK (source IN ('web', 'mcp', 'bot', 'system')),
  client_command_id  uuid NOT NULL,
  payload            bytea NOT NULL,                               -- protobuf
  ruleset_version    text NOT NULL,
  received_at        timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (match_id, seq),
  UNIQUE (match_id, seat_no, client_command_id),                   -- idempotency
  FOREIGN KEY (match_id, seat_no) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE
);

CREATE TABLE match_snapshots (
  match_id         uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  tick             bigint NOT NULL,
  last_seq         bigint NOT NULL,
  ruleset_version  text NOT NULL,
  state_hash       bytea NOT NULL,
  state            bytea NOT NULL,                                 -- compressed
  created_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (match_id, tick)
);

CREATE TABLE match_results (
  match_id         uuid NOT NULL,
  seat_no          smallint NOT NULL,
  rank             smallint NOT NULL CHECK (rank >= 1),
  economy_score    integer NOT NULL CHECK (economy_score BETWEEN 0 AND 1000),
  diplomacy_score  integer NOT NULL CHECK (diplomacy_score BETWEEN 0 AND 1000),
  military_score   integer NOT NULL CHECK (military_score BETWEEN 0 AND 1000),
  total_score      integer GENERATED ALWAYS AS (economy_score + diplomacy_score + military_score) STORED,
  PRIMARY KEY (match_id, seat_no),
  FOREIGN KEY (match_id, seat_no) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE
);

CREATE TABLE chat_messages (
  id              uuid PRIMARY KEY DEFAULT uuidv7(),
  match_id        uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  sender_seat     smallint NOT NULL,
  recipient_seat  smallint,                                        -- NULL means everyone
  body            text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1000),
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX chat_messages_match_idx ON chat_messages (match_id, id);

-- +goose Down
DROP TABLE chat_messages;
DROP TABLE match_results;
DROP TABLE match_snapshots;
DROP TABLE match_commands;
DROP TABLE match_leases;
DROP TABLE match_seats;
DROP TABLE matches;
