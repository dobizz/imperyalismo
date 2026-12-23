-- A ticket opens one game socket. It names the session, so it ends with it, and the session names the
-- player. Expired rows are removed when the next ticket is issued, so the table stays tiny and needs no
-- other index.
-- See docs/design/database.md.

-- +goose Up
CREATE TABLE socket_tickets (
  ticket_hash   bytea PRIMARY KEY,
  session_hash  bytea NOT NULL REFERENCES sessions (token_hash) ON DELETE CASCADE,
  match_id      uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  expires_at    timestamptz NOT NULL
);

-- +goose Down
DROP TABLE socket_tickets;
