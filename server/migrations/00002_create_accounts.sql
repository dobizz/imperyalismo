-- Players, how they sign in, and their browser sessions.
-- See docs/design/database.md.

-- +goose Up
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
CREATE UNIQUE INDEX users_display_name_key ON users (lower(display_name));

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

-- +goose Down
DROP TABLE sessions;
DROP TABLE user_identities;
DROP TABLE users;
