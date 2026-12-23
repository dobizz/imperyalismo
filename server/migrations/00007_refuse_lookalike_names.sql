-- Two display names must differ by more than letter case, spaces, hyphens, underscores, 0 for o,
-- and 1 or i for l. The server allows no letters beyond a to z, so this is the whole rule.
-- See docs/design/database.md.

-- +goose Up
DROP INDEX users_display_name_key;
CREATE UNIQUE INDEX users_display_name_key ON users (translate(lower(display_name), '01i -_', 'oll'));

-- +goose Down
DROP INDEX users_display_name_key;
CREATE UNIQUE INDEX users_display_name_key ON users (lower(display_name));
