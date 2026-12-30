-- A player has one payment page per product that is given out, and what is paid twice is marked.
-- See "Paying twice" in docs/design/monetization.md.

-- +goose Up
ALTER TABLE checkouts
  ADD COLUMN replaced_at   timestamptz, -- when a newer checkout of the same product took its place
  ADD COLUMN duplicate_at  timestamptz, -- when it turned out to sell what another sale gives already
  ADD COLUMN capture_at    timestamptz; -- since when the server is taking the money, until the result is stored
-- Of the checkouts that exist, the newest one stays. Nothing else about the others changes: they are still checked, and
-- still count when they are paid.
UPDATE checkouts c SET replaced_at = now()
WHERE EXISTS (
  SELECT FROM checkouts newer
  WHERE newer.user_id = c.user_id AND newer.product_key = c.product_key AND (newer.created_at, newer.id) > (c.created_at, c.id)
);
CREATE UNIQUE INDEX checkouts_current_idx ON checkouts (user_id, product_key) WHERE replaced_at IS NULL;

-- +goose Down
DROP INDEX checkouts_current_idx;
ALTER TABLE checkouts DROP COLUMN replaced_at, DROP COLUMN duplicate_at, DROP COLUMN capture_at;
