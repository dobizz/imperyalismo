-- Players join a private match by its code alone, so the server looks matches up by it.
-- See docs/design/database.md.

-- +goose Up
CREATE UNIQUE INDEX matches_invite_code_key ON matches (invite_code);

-- +goose Down
DROP INDEX matches_invite_code_key;
