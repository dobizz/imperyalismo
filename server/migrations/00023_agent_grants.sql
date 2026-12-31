-- Which agent of a player may act in which match, and how far. See "Grants" in docs/design/mcp-server.md.

-- +goose Up
CREATE TABLE agent_grants (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  match_id     uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  client_id    text NOT NULL CHECK (char_length(client_id) BETWEEN 1 AND 500), -- OAuth client
  scopes       text[] NOT NULL CHECK (
                 cardinality(scopes) > 0 AND
                 scopes <@ ARRAY['game:read', 'game:economy', 'game:military', 'game:diplomacy', 'game:chat']),
  created_at   timestamptz NOT NULL DEFAULT now(),
  paused_at    timestamptz, -- NULL while it is not paused
  ends_at      timestamptz, -- NULL means as long as the match and the seat
  revoked_at   timestamptz
);
CREATE UNIQUE INDEX agent_grants_active_key ON agent_grants (user_id, match_id, client_id) WHERE revoked_at IS NULL;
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

-- +goose Down
DROP TABLE agent_grant_events, agent_grants;
