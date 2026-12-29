-- What moderators need beside the tables of 00018: which signals somebody has looked at, appeals, whose matches a moderator has
-- looked into, and an audit trail that cannot be rewritten. See "Moderation" in docs/design/anti-cheat.md.

-- +goose Up
ALTER TABLE cheat_signals ADD COLUMN reviewed_at timestamptz;
CREATE INDEX cheat_signals_open_idx ON cheat_signals (user_id) WHERE reviewed_at IS NULL;

CREATE INDEX player_reports_reported_idx ON player_reports (reported_id, created_at DESC);
CREATE INDEX player_reports_reporter_idx ON player_reports (reporter_id, created_at DESC);

ALTER TABLE sanctions
  ADD CONSTRAINT sanctions_reason_check CHECK (char_length(reason) BETWEEN 1 AND 2000),
  ADD CONSTRAINT sanctions_ends_at_check CHECK (ends_at > starts_at);

-- One for each sanction, so a refusal is final.
CREATE TABLE sanction_appeals (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  sanction_id  uuid NOT NULL UNIQUE REFERENCES sanctions (id) ON DELETE CASCADE,
  body         text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
  status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'granted', 'rejected')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  decided_at   timestamptz,
  decided_by   uuid REFERENCES users (id) ON DELETE SET NULL,
  CHECK ((status = 'open') = (decided_at IS NULL))
);
CREATE INDEX sanction_appeals_open_idx ON sanction_appeals (created_at) WHERE status = 'open';

-- The unfinished matches of the players whose cases a moderator has opened. The moderator can never join them.
CREATE TABLE match_inspections (
  match_id      uuid NOT NULL REFERENCES matches (id) ON DELETE CASCADE,
  user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  inspected_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (match_id, user_id)
);
CREATE INDEX match_inspections_user_idx ON match_inspections (user_id);

CREATE INDEX audit_events_target_idx ON audit_events (target, created_at DESC);

-- An event only ever changes to forget a deleted account.
-- +goose StatementBegin
CREATE FUNCTION keep_audit_events() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    IF NEW.id = OLD.id AND NEW.action = OLD.action AND NEW.details = OLD.details AND NEW.created_at = OLD.created_at
      AND (NEW.actor_id IS NULL OR NEW.actor_id IS NOT DISTINCT FROM OLD.actor_id)
      AND (NEW.target = 'user:deleted' OR NEW.target = OLD.target) THEN
      RETURN NEW;
    END IF;
  END IF;
  RAISE EXCEPTION 'an audit event is never changed or deleted';
END
$$;
-- +goose StatementEnd
CREATE TRIGGER audit_events_keep BEFORE UPDATE OR DELETE ON audit_events FOR EACH ROW EXECUTE FUNCTION keep_audit_events();
CREATE TRIGGER audit_events_keep_all BEFORE TRUNCATE ON audit_events FOR EACH STATEMENT EXECUTE FUNCTION keep_audit_events();

-- +goose Down
DROP TRIGGER audit_events_keep_all ON audit_events;
DROP TRIGGER audit_events_keep ON audit_events;
DROP FUNCTION keep_audit_events();
DROP INDEX audit_events_target_idx;
DROP TABLE match_inspections, sanction_appeals;
ALTER TABLE sanctions DROP CONSTRAINT sanctions_ends_at_check, DROP CONSTRAINT sanctions_reason_check;
DROP INDEX player_reports_reporter_idx, player_reports_reported_idx, cheat_signals_open_idx;
ALTER TABLE cheat_signals DROP COLUMN reviewed_at;
