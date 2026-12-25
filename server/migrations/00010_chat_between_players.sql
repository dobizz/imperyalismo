-- Chat names the accounts of both sides, because a seat can pass to another player, who must not read the
-- private messages of the one before. And a player can mute a nation in a match.
-- See docs/design/database.md.

-- +goose Up
ALTER TABLE chat_messages
  ADD COLUMN sender_user_id    uuid REFERENCES users (id) ON DELETE SET NULL,
  ADD COLUMN recipient_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
  DROP CONSTRAINT chat_messages_body_check,
  ADD CONSTRAINT chat_messages_body_check CHECK (char_length(body) BETWEEN 1 AND 500),
  ADD CONSTRAINT chat_messages_recipient_check CHECK (recipient_seat <> sender_seat);
-- For the deletion and the export of an account.
CREATE INDEX chat_messages_sender_idx ON chat_messages (sender_user_id);
CREATE INDEX chat_messages_recipient_idx ON chat_messages (recipient_user_id);

CREATE TABLE chat_mutes (
  match_id    uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  muted_seat  smallint NOT NULL CHECK (muted_seat BETWEEN 1 AND 16),
  PRIMARY KEY (match_id, user_id, muted_seat)
);
CREATE INDEX chat_mutes_user_idx ON chat_mutes (user_id);

-- +goose Down
DROP TABLE chat_mutes;
ALTER TABLE chat_messages
  DROP COLUMN sender_user_id,
  DROP COLUMN recipient_user_id,
  DROP CONSTRAINT chat_messages_recipient_check,
  DROP CONSTRAINT chat_messages_body_check,
  ADD CONSTRAINT chat_messages_body_check CHECK (char_length(body) BETWEEN 1 AND 1000);
