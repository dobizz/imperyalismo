-- What the agents of a player did in a match, for the player to read. See "Call log" in docs/design/mcp-server.md.

-- +goose Up
CREATE TABLE agent_calls (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  grant_id     uuid NOT NULL REFERENCES agent_grants (id) ON DELETE CASCADE,
  tool         text NOT NULL,
  outcome      text NOT NULL,                       -- a fixed name, such as 'answered', 'accepted' or 'limited_reads'
  arguments    jsonb NOT NULL DEFAULT '{}',         -- of an order: keys, numbers and IDs, and never the text of a message
  command_id   uuid,                                -- client_command_id in match_commands, agent_requests or chat_messages
  counted_hour timestamptz,                         -- the hour, if the row counts calls. NULL for a row that is one order
  calls        integer NOT NULL DEFAULT 1 CHECK (calls > 0),
  created_at   timestamptz NOT NULL,                -- when the first of these calls was answered
  last_at      timestamptz NOT NULL                 -- and the last one
);
CREATE INDEX agent_calls_grant_idx ON agent_calls (grant_id, last_at DESC, id DESC);
CREATE UNIQUE INDEX agent_calls_counted_key ON agent_calls (grant_id, counted_hour, tool, outcome) WHERE counted_hour IS NOT NULL;

-- +goose Down
DROP TABLE agent_calls;
