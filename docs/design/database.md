# Database

PostgreSQL 18. Migrations are in `server/migrations`, one per change, never edited after merge.

## What is stored where

| Data | Place |
| --- | --- |
| Accounts, lobby, billing, moderation | Tables below |
| Live world: units, stock, treaties, standing orders | Match memory, saved as snapshots plus the command log |
| Game data: nations, goods, units, technologies | `content/` files, pinned to a match by hash |

Live world state is deliberately not in tables. Writing thousands of changing rows five times a second would be slow, and a second copy could disagree with the simulation.

## Conventions

- Keys are UUIDv7, except where a natural key is clearer.
- Times are `timestamptz`. Game time is a `bigint` tick.
- Money is `bigint` in minor units with a currency code.
- States are `text` with a `CHECK`, which is easier to change than an enum.

## Accounts

```sql
CREATE TABLE users (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  display_name  text CHECK (char_length(display_name) BETWEEN 3 AND 24),  -- NULL until chosen after first login
  email         text,
  locale        text NOT NULL DEFAULT 'en',
  role          text NOT NULL DEFAULT 'player' CHECK (role IN ('player', 'moderator', 'admin')),
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'banned', 'deleted')),
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_seen_at  timestamptz
);
-- Names that look alike count as the same: case, separators, 0 and o, and 1, i and l do not matter.
CREATE UNIQUE INDEX users_display_name_key ON users (translate(lower(display_name), '01i -_', 'oll'));

-- Identity is (issuer, subject). Email is contact data only.
CREATE TABLE user_identities (
  issuer      text NOT NULL CHECK (issuer <> ''),
  subject     text NOT NULL CHECK (subject <> ''),
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (issuer, subject)
);
CREATE INDEX user_identities_user_idx ON user_identities (user_id);

-- Only a hash is stored, so a database leak does not expose live sessions.
CREATE TABLE sessions (
  token_hash  bytea PRIMARY KEY,
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  user_agent  text,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  revoked_at  timestamptz
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

-- Which alerts a player wants, and when. Without a row there are none.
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
```

## Matches

```sql
CREATE TABLE matches (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  name             text NOT NULL CHECK (char_length(name) BETWEEN 3 AND 60),
  host_user_id     uuid REFERENCES users (id) ON DELETE SET NULL,
  status           text NOT NULL DEFAULT 'lobby'
                   CHECK (status IN ('lobby', 'starting', 'running', 'paused', 'finished', 'cancelled')),
  duration_days    smallint CHECK (duration_days IN (7, 14, 30)),  -- NULL means infinite
  max_seats        smallint NOT NULL DEFAULT 16 CHECK (max_seats BETWEEN 2 AND 16),
  is_private       boolean NOT NULL DEFAULT false,
  invite_code      text UNIQUE CHECK (char_length(invite_code) >= 16),  -- secret; only the host may read it
  is_tutorial      boolean NOT NULL DEFAULT false,                 -- one player learns the game in it, and it counts for nothing
  ruleset_version  text NOT NULL,
  content_hash     bytea NOT NULL,
  seed             bytea NOT NULL CHECK (octet_length(seed) >= 16),  -- secret until finished; write 32 random bytes
  current_tick     bigint NOT NULL DEFAULT 0 CHECK (current_tick >= 0),
  end_tick         bigint CHECK (end_tick > 0),
  created_at       timestamptz NOT NULL DEFAULT now(),
  started_at       timestamptz,
  finished_at      timestamptz,
  suspended_since  timestamptz,                                    -- a server found it without one that can run it, see "Matches of other rules" in architecture.md
  winner_seat      smallint CHECK (winner_seat BETWEEN 1 AND 16),  -- NULL while the match goes on, or if nobody won
  finished_tick    bigint CHECK (finished_tick > 0),
  ended_by         text CHECK (ended_by IN ('time', 'last_nation', 'nobody')),
  cleared_at       timestamptz,                                    -- when nothing was left of what is kept for 90 days after the end
  CONSTRAINT matches_ending_check CHECK (  -- a match that ended before there were results has neither
    (finished_tick IS NULL) = (ended_by IS NULL) AND (finished_tick IS NULL OR status = 'finished')),
  CHECK ((duration_days IS NULL) = (end_tick IS NULL)),
  CHECK (is_private = (invite_code IS NOT NULL)),
  CONSTRAINT matches_tutorial_is_private CHECK (is_private OR NOT is_tutorial),
  CONSTRAINT matches_cleared_check CHECK (cleared_at IS NULL OR (status = 'finished' AND finished_at IS NOT NULL))
);
CREATE INDEX matches_status_idx ON matches (status, created_at DESC);
CREATE INDEX matches_suspended_idx ON matches (suspended_since) WHERE suspended_since IS NOT NULL;
CREATE INDEX matches_uncleared_idx ON matches (finished_at) WHERE status = 'finished' AND cleared_at IS NULL;

CREATE TABLE match_seats (
  match_id        uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  seat_no         smallint NOT NULL CHECK (seat_no BETWEEN 1 AND 16),
  user_id         uuid REFERENCES users (id) ON DELETE SET NULL,
  controller      text NOT NULL CHECK (controller IN ('human', 'bot')),
  bot_level       text CHECK (bot_level IN ('easy', 'medium', 'hard', 'insane')),
  nation_key      text,                                            -- NULL until picked or assigned
  picked          boolean NOT NULL DEFAULT false,                  -- true for a premium reservation
  joined_at       timestamptz NOT NULL DEFAULT now(),
  eliminated_tick bigint,                                          -- when the nation lost; user_id stays, so nobody rejoins
  elimination     text CHECK (elimination IN ('military', 'economic', 'diplomatic', 'resigned')),
  last_seen_tick  bigint CHECK (last_seen_tick >= 0),              -- last connection of the player, NULL before the first; a caretaker comes long after it
  joined_tick     bigint CHECK (joined_tick >= 0),                 -- when the player took over from a bot, NULL if there from the start
  PRIMARY KEY (match_id, seat_no),
  UNIQUE (match_id, nation_key),                                   -- first come, first served
  UNIQUE (match_id, user_id),                                      -- one seat per account
  CHECK ((controller = 'bot') = (bot_level IS NOT NULL)),
  CHECK (NOT picked OR nation_key IS NOT NULL),
  CHECK ((eliminated_tick IS NULL) = (elimination IS NULL))
);
CREATE INDEX match_seats_user_idx ON match_seats (user_id);

-- Who has left a match that had started. They can never join it again.
CREATE TABLE match_departures (
  match_id   uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  left_tick  bigint NOT NULL CHECK (left_tick >= 0),
  left_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (match_id, user_id)
);
CREATE INDEX match_departures_user_idx ON match_departures (user_id);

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

-- The hash of the state every 300 ticks, for the verification of a match. Secret, like the state.
CREATE TABLE match_state_hashes (
  match_id         uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  tick             bigint NOT NULL CHECK (tick >= 0),
  last_seq         bigint NOT NULL,                                -- newest command that the match knew at that tick
  ruleset_version  text NOT NULL,
  state_hash       bytea NOT NULL,                                 -- the first one stays, whatever a recovery gives
  PRIMARY KEY (match_id, tick)
);

-- Why the server paused a match by itself, see "Ledger audit" in architecture.md. Secret, like the state.
CREATE TABLE match_pauses (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  match_id    uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  tick        bigint NOT NULL CHECK (tick > 0),                    -- the one that went wrong, which nobody saw
  details     jsonb NOT NULL,                                      -- what does not add up. It names nations, never players
  paused_at   timestamptz NOT NULL DEFAULT now(),
  resumed_at  timestamptz                                          -- when an operator let the match go on
);
CREATE INDEX match_pauses_match_idx ON match_pauses (match_id);
CREATE INDEX match_pauses_open_idx ON match_pauses (paused_at) WHERE resumed_at IS NULL;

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

-- The timeline of the results. What it leaves out is how nations lost, which is in match_seats. The seats say who is meant,
-- so nothing here names a player.
CREATE TABLE match_events (
  match_id      uuid NOT NULL,
  event_no      smallint NOT NULL CHECK (event_no >= 1),
  tick          bigint NOT NULL CHECK (tick >= 0),
  kind          text NOT NULL CHECK (kind IN ('annexation', 'embargo', 'claim', 'condemnation')),
  seat_no       smallint NOT NULL,  -- was annexed, or brought the resolution
  other_seat    smallint NOT NULL CHECK (other_seat <> seat_no),
  province_key  text,               -- only for a claim
  PRIMARY KEY (match_id, event_no),
  FOREIGN KEY (match_id, seat_no) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE,
  FOREIGN KEY (match_id, other_seat) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE,
  CHECK ((kind = 'claim') = (province_key IS NOT NULL))
);

CREATE TABLE match_daily_scores (
  match_id     uuid NOT NULL,
  seat_no      smallint NOT NULL,
  tick         bigint NOT NULL CHECK (tick > 0),
  total_score  smallint NOT NULL CHECK (total_score BETWEEN 0 AND 3000),
  PRIMARY KEY (match_id, seat_no, tick),
  FOREIGN KEY (match_id, seat_no) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE
);

-- The accounts say who may read a private message, because a seat can pass to another player.
CREATE TABLE chat_messages (
  id                 uuid PRIMARY KEY DEFAULT uuidv7(),            -- also the order
  match_id           uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  sender_seat        smallint NOT NULL,
  sender_user_id     uuid REFERENCES users (id) ON DELETE SET NULL,
  recipient_seat     smallint,                                     -- NULL means everyone
  recipient_user_id  uuid REFERENCES users (id) ON DELETE SET NULL, -- NULL also for a bot
  body               text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 500),
  created_at         timestamptz NOT NULL DEFAULT now(),
  client_message_id  uuid,                                         -- what an agent chose, NULL for a message of a browser
  CHECK (recipient_seat <> sender_seat)
);
CREATE UNIQUE INDEX chat_messages_client_key ON chat_messages (match_id, sender_user_id, client_message_id)
  WHERE client_message_id IS NOT NULL;
CREATE INDEX chat_messages_match_idx ON chat_messages (match_id, id);
CREATE INDEX chat_messages_sender_idx ON chat_messages (sender_user_id);
CREATE INDEX chat_messages_recipient_idx ON chat_messages (recipient_user_id);

-- Whose messages a player does not want to see in a match.
CREATE TABLE chat_mutes (
  match_id    uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  muted_seat  smallint NOT NULL CHECK (muted_seat BETWEEN 1 AND 16),
  PRIMARY KEY (match_id, user_id, muted_seat)
);
CREATE INDEX chat_mutes_user_idx ON chat_mutes (user_id);

-- Opens one game socket. The session names the player. Using a ticket deletes it, and issuing one deletes
-- those that have expired.
CREATE TABLE socket_tickets (
  ticket_hash   bytea PRIMARY KEY,
  session_hash  bytea NOT NULL REFERENCES sessions (token_hash) ON DELETE CASCADE,
  match_id      uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  expires_at    timestamptz NOT NULL                               -- 30 seconds after it was issued
);
```

## Trust and safety

Only for operators: nothing here may reach a player, bot or agent. The server writes `cheat_signals`, see [Detection](anti-cheat.md#detection). Players and moderators write the rest, see [Moderation](anti-cheat.md#moderation). The one exception is that a player sees the sanctions against them and their own appeals.

```sql
-- The evidence has counts, ticks and seat numbers. It never names an account, which would outlive its deletion.
CREATE TABLE cheat_signals (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  match_id    uuid REFERENCES matches (id) ON DELETE SET NULL,
  kind        text NOT NULL,
  weight      smallint NOT NULL CHECK (weight BETWEEN 1 AND 100),
  evidence    jsonb NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  reviewed_at timestamptz  -- When a moderator marked it as looked at.
);
CREATE INDEX cheat_signals_user_idx ON cheat_signals (user_id, created_at DESC);
CREATE INDEX cheat_signals_open_idx ON cheat_signals (user_id) WHERE reviewed_at IS NULL;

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
CREATE INDEX player_reports_reported_idx ON player_reports (reported_id, created_at DESC);
CREATE INDEX player_reports_reporter_idx ON player_reports (reporter_id, created_at DESC);

CREATE TABLE sanctions (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  kind        text NOT NULL CHECK (kind IN ('warning', 'unranked', 'chat_mute', 'suspension', 'ban')),
  reason      text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 2000),
  issued_by   uuid REFERENCES users (id) ON DELETE SET NULL,
  starts_at   timestamptz NOT NULL DEFAULT now(),
  ends_at     timestamptz CHECK (ends_at > starts_at),
  lifted_at   timestamptz
);
CREATE INDEX sanctions_user_idx ON sanctions (user_id);

-- One for each sanction, so a refusal is final.
CREATE TABLE sanction_appeals (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  sanction_id  uuid NOT NULL UNIQUE REFERENCES sanctions (id) ON DELETE CASCADE,
  body         text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
  status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'granted', 'rejected')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  decided_at   timestamptz,
  decided_by   uuid REFERENCES users (id) ON DELETE SET NULL,
  CHECK ((status = 'open') = (decided_at IS NULL))
);
CREATE INDEX sanction_appeals_open_idx ON sanction_appeals (created_at) WHERE status = 'open';

-- The unfinished matches of the players whose cases a moderator has opened. The moderator can never join them.
CREATE TABLE match_inspections (
  match_id      uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  inspected_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (match_id, user_id)
);
CREATE INDEX match_inspections_user_idx ON match_inspections (user_id);

CREATE TABLE audit_events (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  actor_id    uuid REFERENCES users (id) ON DELETE SET NULL,
  action      text NOT NULL,
  target      text NOT NULL,
  details     jsonb NOT NULL DEFAULT '{}',
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_events_target_idx ON audit_events (target, created_at DESC);
```

- **Whether a player is suspended or banned** follows from the sanctions in force at that moment (`standing` in `store/sanctions.go`), so it ends without a job. `users.status` has only what an operator sets by hand, and counts first.
- **An audit event is never changed or deleted.** The triggers `audit_events_keep` and `audit_events_keep_all` refuse it, except for removing a deleted account: `actor_id` becomes null, and the target `user:deleted`. `actor_id` is also null for an operator with `cmd/admin`, and `details` does not say who that was. `target` is `user:<id>` or `none`, and `details` never names a player. What the commands of an operator write is in [anti-cheat.md](anti-cheat.md#the-audit-trail).

## Billing

```sql
-- Written before the provider hears of the sale. Its id travels with the payment, so an answer or
-- notification always leads back to the player. Prices are those shown at the time.
CREATE TABLE checkouts (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id          uuid REFERENCES users (id) ON DELETE SET NULL,
  provider         text NOT NULL CHECK (provider <> ''),
  provider_ref     text CHECK (provider_ref <> ''),                -- NULL until the provider answers
  product_key      text NOT NULL,
  plan_ref         text CHECK (plan_ref <> ''),                    -- the provider's plan; NULL for a single payment
  amount_minor     bigint NOT NULL CHECK (amount_minor > 0),
  currency         char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  approve_url      text,                                           -- hosted page where the player pays
  status           text NOT NULL DEFAULT 'open'
                   CHECK (status IN ('open', 'pending', 'paid', 'underpaid', 'mismatch', 'failed', 'expired')),
  provider_status  text,                                           -- the provider's own word, as last read
  read_at          timestamptz,                                    -- when it was last read
  version          bigint NOT NULL DEFAULT 0,                      -- grows with each result; stops an older one winning
  next_check_at    timestamptz,                                    -- NULL when nothing can change any more
  created_at       timestamptz NOT NULL DEFAULT now(),
  replaced_at      timestamptz,                                    -- when a newer checkout of the same product took its place
  duplicate_at     timestamptz,                                    -- when it turned out to sell what another sale gives already
  capture_at       timestamptz,                                    -- since when the server is taking the money, until the result is stored
  UNIQUE (provider, provider_ref)
);
-- A player has one current checkout per product, so two calls at the same moment cannot make two.
CREATE UNIQUE INDEX checkouts_current_idx ON checkouts (user_id, product_key) WHERE replaced_at IS NULL;
CREATE INDEX checkouts_user_idx ON checkouts (user_id, created_at DESC);
CREATE INDEX checkouts_check_idx ON checkouts (next_check_at) WHERE next_check_at IS NOT NULL;

-- Provider events are stored first and processed once.
CREATE TABLE billing_events (
  provider         text NOT NULL CHECK (provider <> ''),
  event_id         text NOT NULL CHECK (event_id <> ''),
  payload          jsonb NOT NULL,                                 -- which payment it is about, never the payer's details
  received_at      timestamptz NOT NULL DEFAULT now(),
  processed_at     timestamptz,
  next_attempt_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider, event_id)
);
CREATE INDEX billing_events_open_idx ON billing_events (next_attempt_at) WHERE processed_at IS NULL;

CREATE TABLE subscriptions (
  id                  uuid PRIMARY KEY DEFAULT uuidv7(),
  checkout_id         uuid NOT NULL UNIQUE REFERENCES checkouts (id),
  user_id             uuid REFERENCES users (id) ON DELETE SET NULL,
  provider            text NOT NULL,
  provider_ref        text NOT NULL,
  plan_key            text NOT NULL,
  status              text NOT NULL CHECK (status IN ('trialing', 'active', 'past_due', 'canceled')),
  current_period_end  timestamptz NOT NULL,
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_ref)
);
CREATE INDEX subscriptions_user_idx ON subscriptions (user_id);

-- Single payments that became final. One can buy a fixed period or something for ever.
CREATE TABLE purchases (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  checkout_id   uuid NOT NULL UNIQUE REFERENCES checkouts (id),
  user_id       uuid REFERENCES users (id) ON DELETE SET NULL,
  provider      text NOT NULL,
  provider_ref  text NOT NULL,
  product_key   text NOT NULL,
  amount_minor  bigint NOT NULL CHECK (amount_minor >= 0),
  currency      char(3) NOT NULL,
  status        text NOT NULL CHECK (status IN ('paid', 'refunded', 'disputed')),
  starts_at     timestamptz NOT NULL,
  ends_at       timestamptz CHECK (ends_at > starts_at),           -- NULL means for ever
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, provider_ref)
);
CREATE INDEX purchases_user_idx ON purchases (user_id);

-- The game reads only this table. It never asks the payment provider.
CREATE TABLE entitlements (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  key         text NOT NULL CHECK (key IN ('nation_pick', 'infinite_match', 'mcp_access', 'cosmetic')),
  item_key    text,                                                -- which cosmetic
  source      text NOT NULL,                                       -- e.g. subscription:<id>
  starts_at   timestamptz NOT NULL DEFAULT now(),
  ends_at     timestamptz,
  revoked_at  timestamptz,
  CHECK ((key = 'cosmetic') = (item_key IS NOT NULL)),
  UNIQUE NULLS NOT DISTINCT (user_id, key, item_key, source)
);
```

The provider is always asked for the current state, and `version` makes the newest answer win. A payment that is not final yet exists only as a checkout, so nothing is granted for it. The `entitlements.source` of a sale is `subscription:<id>` or `purchase:<id>`. `subscriptions.current_period_end` is the end of what was paid for. After a failed renewal, `entitlements.ends_at` is up to 7 days later, which is the [grace](monetization.md#how-it-works).

## MCP agents

```sql
-- Which agent of a player may act in which match, and how far.
CREATE TABLE agent_grants (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  match_id     uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  client_id    text NOT NULL CHECK (char_length(client_id) BETWEEN 1 AND 500), -- OAuth client
  scopes       text[] NOT NULL CHECK (
                 cardinality(scopes) > 0 AND
                 scopes <@ ARRAY['game:read', 'game:economy', 'game:military', 'game:diplomacy', 'game:chat']),
  created_at   timestamptz NOT NULL DEFAULT now(),
  paused_at    timestamptz,                                        -- NULL while it is not paused
  ends_at      timestamptz,                                        -- NULL means as long as the match and the seat
  revoked_at   timestamptz
);
CREATE UNIQUE INDEX agent_grants_active_key ON agent_grants (user_id, match_id, client_id)
  WHERE revoked_at IS NULL;
CREATE INDEX agent_grants_match_idx ON agent_grants (match_id);

-- What the player did with a grant, and what it allowed from then on. A row is never changed.
CREATE TABLE agent_grant_events (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  grant_id    uuid NOT NULL REFERENCES agent_grants (id) ON DELETE CASCADE,
  action      text NOT NULL CHECK (action IN ('granted', 'changed', 'paused', 'resumed', 'revoked')),
  scopes      text[] NOT NULL,
  ends_at     timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX agent_grant_events_grant_idx ON agent_grant_events (grant_id, created_at);

-- Commands of agents that give away the land of the player, which wait for the player.
CREATE TABLE agent_requests (
  id                 uuid PRIMARY KEY DEFAULT uuidv7(), -- also the ID of the command that runs once it is confirmed
  grant_id           uuid NOT NULL REFERENCES agent_grants (id) ON DELETE CASCADE,
  client_command_id  uuid NOT NULL,                     -- what the agent chose
  payload            bytea NOT NULL,                    -- Protobuf, as the agent sent it
  shown              jsonb NOT NULL,                    -- what the player is asked, as it was then
  created_at         timestamptz NOT NULL DEFAULT now(),
  expires_at         timestamptz NOT NULL,
  decision           text CHECK (decision IN ('confirmed', 'declined')), -- NULL while the player has not answered
  decided_at         timestamptz,
  result             smallint,                          -- what the match answered to a confirmed one
  result_tick        bigint,
  UNIQUE (grant_id, client_command_id),
  CHECK ((decision IS NULL) = (decided_at IS NULL)),
  CHECK (result IS NULL OR decision = 'confirmed')
);

-- What agents did, for their player to read: an order in each row, or how often a tool had the same outcome in an hour.
CREATE TABLE agent_calls (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  grant_id      uuid NOT NULL REFERENCES agent_grants (id) ON DELETE CASCADE,
  tool          text NOT NULL,
  outcome       text NOT NULL,                       -- a fixed name, such as 'answered', 'accepted' or 'limited_reads'
  arguments     jsonb NOT NULL DEFAULT '{}',         -- of an order: keys, numbers and IDs, never the text of a message
  command_id    uuid,                                -- client_command_id in match_commands, agent_requests or chat_messages
  counted_hour  timestamptz,                         -- the hour, if the row counts calls. NULL for an order
  calls         integer NOT NULL DEFAULT 1 CHECK (calls > 0),
  created_at    timestamptz NOT NULL,                -- when the first of these calls was answered
  last_at       timestamptz NOT NULL                 -- and the last one
);
CREATE INDEX agent_calls_grant_idx ON agent_calls (grant_id, last_at DESC, id DESC);
CREATE UNIQUE INDEX agent_calls_counted_key ON agent_calls (grant_id, counted_hour, tool, outcome)
  WHERE counted_hour IS NOT NULL;
```

What a grant means and what ends it is in [mcp-server.md](mcp-server.md#grants). A revoked grant is never used again: allowing the same agent once more makes a new row. A grant from a lobby that the player leaves or the host cancels is deleted, because nothing was played. A request goes with its grant, see [mcp-server.md](mcp-server.md#ceding-land). That it ran out is worked out from the clock of the database, so nobody has to look for old ones. What `agent_calls` has and leaves out is in [mcp-server.md](mcp-server.md#call-log). It is not needed to replay a match.

## Retention

| Data | Kept |
| --- | --- |
| Snapshots, running match | Newest 12 plus one per day |
| Commands, state hashes and final snapshot | 90 days after the end, longer if a report is open. See [below](#what-goes-90-days-after-the-end) |
| Commands, infinite match | 90 days after they were stored, and as long as one of the newest 12 snapshots lacks them. See [below](#old-commands-of-an-infinite-match) |
| State hashes, infinite match | As long as the match can be replayed to them: until the oldest snapshot that is left is newer |
| Choices of alerts, with the secret that stops them | As long as the account |
| When emails with alerts were sent | 24 hours, and then until the next look, once an hour. What they said is not stored |
| Up to which tick a player was told of a match | Until the match is over or the player leaves it, looked at once an hour |
| Socket tickets | 30 seconds, then until the next one is issued |
| Chat, grants to agents with their history and their requests to the player, agent calls | 90 days after the end. See [below](#what-goes-90-days-after-the-end) |
| Calls of agents, infinite match | 90 days after they were stored, looked at once an hour. The grants and the chat of such a match stay, see [#82](https://github.com/dobizz/imperyalismo/issues/82) |
| Who has left a match | As long as the match and the account |
| Why a match was paused | As long as the match. There are few |
| Results with their timeline | As long as the match. They are written only when it ends |
| Abuse signals, reports about a player, sanctions with their appeals | As long as the account of the player that they are about. No shorter period is decided, see [#105](https://github.com/dobizz/imperyalismo/issues/105) |
| Which matches a moderator has looked into | As long as the match and the account of the moderator |
| Audit events | Not decided either. They stay, without the account of who did it or whom it was about once that is deleted |
| Checkouts, subscriptions, purchases | As tax law requires, detached from a deleted account |

### What goes 90 days after the end

Every server looks once an hour for matches that ended more than 90 days ago, by `finished_at` and the clock of the database. `store.ClearMatch` removes their chat, grants to agents, commands, state hashes and snapshots, in statements that remove 5,000 rows of each at most, and 20 snapshots, because those are large. A statement takes 10 to 20 ms with 1.5 million commands in the log, because it finds the rows by their match. The look for matches uses `matches_uncleared_idx`, which leaves out those that are done.

- **Only a match that has ended loses anything:** its status is `finished` and it has a `finished_at`. Results, timeline, daily scores, seats, departures and mutes are not touched. An infinite match that has ended counts as well, and until its 90 days are over nothing more is removed from it.
- **The snapshots go first, the oldest at the beginning,** and the rest of the log only when none is left. So whoever finds a snapshot still has every command that it needs. [Verification](architecture.md#match-lifecycle-and-persistence) of a match without snapshots cannot tell, and does not take half a log for an altered one.
- **All snapshots stay as long as the final one,** not only that one. Each has a hash that the verification uses.
- **Several servers** can do this at once. A statement locks the match and never waits for a lock, so one that comes second does nothing. It needs no lease, because nobody runs a match that has ended.
- **A failure** is logged, and tried again an hour later.
- **`cleared_at`** is set once nothing is left.
- **An open report** about a match keeps its commands, hashes and snapshots, by the condition `isHeld` in `store/retention.go`. They go within an hour or so after the last report is closed. The chat and the grants to agents go after 90 days even so, as the table says.
- **Agent calls** go before the grants, because a grant can have many: 5,000 at a time, and a grant only when none of its calls is left.

For checkouts, subscriptions and purchases, the table does not say how long the law requires them. Nothing removes them.

### Old commands of an infinite match

The server that runs a match without an end looks once an hour for commands to remove. `store.PruneCommands` does it in statements that remove 5,000 at most and need the lease, like every write to a match. One of them takes about 10 ms with a million commands in the log, because it follows the primary key from the lowest `seq`.

- **A command goes** if its `received_at` is more than 90 days ago **and** each of the newest 12 snapshots includes it (`seq <= last_seq`). With fewer than 12 snapshots nothing goes. So a recovery still works if it has to fall back to the oldest of these.
- **A snapshot that lacks a removed command goes too**, in the same statement. These are daily ones from about 90 days ago and before. A match that went on from there would run without the missing commands and silently become another one. Without them recovery reports `ErrNoSnapshot`, and the match stays as it is until somebody looks at it.
- **State hashes from before the oldest snapshot that is left go too**, in the same statement. A replay starts at that snapshot, so nothing can be compared with them any more. As long as no command was removed, all of them stay.
- **Numbers are never used twice.** The next `seq` follows the highest that the snapshot or the log knows, and every snapshot that is left includes all removed commands.
- **An ID can be used again** once the log has forgotten it and the seat has had 256 newer results. It then counts as a new command. That is harmless: a client repeats a command within seconds, only for its own seat, and could send the same order with a new ID anyway.
- **A timed match** keeps all its commands and state hashes until [90 days after its end](#what-goes-90-days-after-the-end).

Deleting an account removes the row in `users`, and with it the identities, sessions, email, name, choices of alerts and entitlements. Every reference to `users` therefore needs `ON DELETE CASCADE`, or `ON DELETE SET NULL` where the row must outlive the player. Data that names a player in any other way, such as in JSON, must be cleaned in `store.DeleteUser`.

- In a match that has not ended, the player's seat passes to a medium bot, so the other players' match continues. This includes a running match that the player hosts, which then has no host.
- A match that the player hosts and that is still in the lobby is cancelled, because nobody else could start it.
- A match that the player named after themselves is renamed, also one that they have left.
- When the player was last connected to a match, and when they took over a seat, is deleted, also for matches that have ended. So is which matches they have left.
- The results of a match stay for the others. They name a seat and its nation, and no longer a player.
- Chat messages stay for the time above, without the accounts of the sender and the recipient. What the player muted is deleted.

Abuse signals about the player go with the account, and so do reports about them, their sanctions and appeals. A report that the player made stays, without saying who made it. In the texts of reports, sanctions and appeals of others, `store.DeleteUser` replaces the name and the email address of the player by `[deleted]`. A name counts only as a whole word, and only in texts about people who have been in a match with the player or in reports that the player made. Otherwise somebody could choose an ordinary word as a name and delete it from everybody's evidence. The email address goes from all texts. So a name that is written elsewhere or spelled in another way stays. Audit events have no texts.

A player can download the same data as JSON first, with the choices of alerts and when emails were sent, but not the secret that stops them, with the last visit to each match, with the matches that they have left and when, with the results and the daily scores of their own nation in matches that are over, with the chat messages that they wrote and whom they muted, but not what others wrote to them. The sanctions against them and their appeals are in it, without who decided. Signals, reports and audit events are not, because they are for operators only ([#105](https://github.com/dobizz/imperyalismo/issues/105)). Keycloak has its own record of the login, which this does not remove; see the [identity runbook](../runbooks/identity.md#a-player-wants-to-be-forgotten).
