-- What a player has paid for or been given.
-- See docs/design/database.md.

-- +goose Up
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

-- +goose Down
DROP TABLE entitlements;
