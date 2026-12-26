-- How and when a finished match ended, and the timeline of its results. All of it is written once, together with
-- match_results. The seats say which player and nation is meant, so nothing here names a player.
-- See docs/design/database.md.

-- +goose Up
ALTER TABLE matches
  ADD COLUMN finished_tick bigint CHECK (finished_tick > 0),
  ADD COLUMN ended_by      text CHECK (ended_by IN ('time', 'last_nation', 'nobody')),
  ADD CONSTRAINT matches_ending_check CHECK (
    (finished_tick IS NULL) = (ended_by IS NULL) AND (finished_tick IS NULL OR status = 'finished'));

CREATE TABLE match_events (
  match_id      uuid NOT NULL,
  event_no      smallint NOT NULL CHECK (event_no >= 1),
  tick          bigint NOT NULL CHECK (tick >= 0),
  kind          text NOT NULL CHECK (kind IN ('annexation', 'embargo', 'claim', 'condemnation')),
  seat_no       smallint NOT NULL,
  other_seat    smallint NOT NULL CHECK (other_seat <> seat_no),
  province_key  text,
  PRIMARY KEY (match_id, event_no),
  FOREIGN KEY (match_id, seat_no) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE,
  FOREIGN KEY (match_id, other_seat) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE,
  CHECK ((kind = 'claim') = (province_key IS NOT NULL))
);

CREATE TABLE match_daily_scores (
  match_id     uuid NOT NULL,
  seat_no      smallint NOT NULL,
  tick         bigint NOT NULL CHECK (tick > 0),
  total_score  smallint NOT NULL CHECK (total_score BETWEEN 0 AND 3000),
  PRIMARY KEY (match_id, seat_no, tick),
  FOREIGN KEY (match_id, seat_no) REFERENCES match_seats (match_id, seat_no) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE match_daily_scores;
DROP TABLE match_events;
ALTER TABLE matches
  DROP CONSTRAINT matches_ending_check,
  DROP COLUMN ended_by,
  DROP COLUMN finished_tick;
