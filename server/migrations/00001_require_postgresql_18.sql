-- Baseline. Later migrations rely on uuidv7(), which PostgreSQL 18 introduced.
-- Failing here gives a clear message instead of a confusing one halfway through.
-- It creates nothing, so rolling it back has nothing to undo.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF current_setting('server_version_num')::integer < 180000 THEN
    RAISE EXCEPTION 'Imperyalismo needs PostgreSQL 18 or newer, but this server is %',
      current_setting('server_version');
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
