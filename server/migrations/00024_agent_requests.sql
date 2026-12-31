-- Commands of agents that give away the land of the player, which wait for the player. See "Ceding land" in
-- docs/design/mcp-server.md.

-- +goose Up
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

-- What an agent writes can be repeated with the same ID, like its commands.
ALTER TABLE chat_messages ADD COLUMN client_message_id uuid; -- NULL for a message from a socket
CREATE UNIQUE INDEX chat_messages_client_key ON chat_messages (match_id, sender_user_id, client_message_id)
  WHERE client_message_id IS NOT NULL;

-- +goose Down
DROP TABLE agent_requests;
ALTER TABLE chat_messages DROP COLUMN client_message_id;
