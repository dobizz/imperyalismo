package store

import (
	"context"
	"errors"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// ExportUser returns everything stored about a player as one JSON document, or ErrNotFound. It
// leaves out secrets, such as the hashes of session tokens, and everything about other players.
func (s *Store) ExportUser(ctx context.Context, id UserID) ([]byte, error) {
	var document []byte
	err := s.pool.QueryRow(ctx, `
		SELECT jsonb_pretty(jsonb_build_object(
			'account', to_jsonb(u),
			'identities', (
				SELECT coalesce(jsonb_agg(to_jsonb(i) - 'user_id' ORDER BY i.created_at), '[]')
				FROM user_identities i WHERE i.user_id = u.id),
			'sessions', (
				SELECT coalesce(jsonb_agg(to_jsonb(s) - 'user_id' - 'token_hash' ORDER BY s.created_at), '[]')
				FROM sessions s WHERE s.user_id = u.id),
			'entitlements', (
				SELECT coalesce(jsonb_agg(to_jsonb(e) - 'user_id' ORDER BY e.starts_at, e.id), '[]')
				FROM entitlements e WHERE e.user_id = u.id),
			'checkouts', (
				SELECT coalesce(jsonb_agg(to_jsonb(c) - 'user_id' - 'version' - 'next_check_at' - 'capture_at' ORDER BY c.created_at, c.id), '[]')
				FROM checkouts c WHERE c.user_id = u.id),
			'subscriptions', (
				SELECT coalesce(jsonb_agg(to_jsonb(b) - 'user_id' ORDER BY b.id), '[]')
				FROM subscriptions b WHERE b.user_id = u.id),
			'purchases', (
				SELECT coalesce(jsonb_agg(to_jsonb(b) - 'user_id' ORDER BY b.created_at, b.id), '[]')
				FROM purchases b WHERE b.user_id = u.id),
			'sanctions', (
				SELECT coalesce(jsonb_agg(to_jsonb(x) - 'user_id' - 'issued_by' || jsonb_build_object('appeal', (
					SELECT to_jsonb(a) - 'id' - 'sanction_id' - 'decided_by' FROM sanction_appeals a WHERE a.sanction_id = x.id
				)) ORDER BY x.starts_at, x.id), '[]')
				FROM sanctions x WHERE x.user_id = u.id),
			'alerts', (
				SELECT to_jsonb(a) - 'user_id' - 'stop_token' || jsonb_build_object('matches', (
					SELECT coalesce(jsonb_agg(to_jsonb(k) - 'user_id' ORDER BY k.match_id), '[]') FROM alert_marks k WHERE k.user_id = u.id))
				FROM alert_settings a WHERE a.user_id = u.id),
			'matches', (
				SELECT coalesce(jsonb_agg(jsonb_build_object(
					'id', m.id, 'name', m.name, 'status', m.status, 'created_at', m.created_at,
					'host', m.host_user_id IS NOT DISTINCT FROM u.id,
					'seat', to_jsonb(p) - 'user_id' - 'match_id',
					'left', to_jsonb(d) - 'user_id' - 'match_id',
					'result', to_jsonb(r) - 'match_id' - 'seat_no',
					'daily_scores', (
						SELECT coalesce(jsonb_agg(jsonb_build_object('tick', d.tick, 'total_score', d.total_score) ORDER BY d.tick), '[]')
						FROM match_daily_scores d WHERE d.match_id = p.match_id AND d.seat_no = p.seat_no),
					'agent_grants', (
						SELECT coalesce(jsonb_agg(to_jsonb(g) - 'user_id' - 'match_id' || jsonb_build_object('history', (
							SELECT coalesce(jsonb_agg(to_jsonb(e) - 'id' - 'grant_id' ORDER BY e.created_at, e.id), '[]')
							FROM agent_grant_events e WHERE e.grant_id = g.id), 'requests', (
							SELECT coalesce(jsonb_agg(to_jsonb(q) - 'id' - 'grant_id' - 'payload' ORDER BY q.created_at, q.id), '[]')
							FROM agent_requests q WHERE q.grant_id = g.id), 'calls', (
							SELECT coalesce(jsonb_agg(to_jsonb(a) - 'id' - 'grant_id' - 'counted_hour' ORDER BY a.created_at, a.id), '[]')
							FROM (SELECT * FROM agent_calls c WHERE c.grant_id = g.id ORDER BY c.last_at DESC, c.id DESC LIMIT $2) a)) ORDER BY g.created_at, g.id), '[]')
						FROM agent_grants g WHERE g.match_id = m.id AND g.user_id = u.id),
					'chat_messages', (
						SELECT coalesce(jsonb_agg(to_jsonb(c) - 'match_id' - 'sender_user_id' - 'recipient_user_id' ORDER BY c.id), '[]')
						FROM chat_messages c WHERE c.match_id = m.id AND c.sender_user_id = u.id),
					'muted_seats', (
						SELECT coalesce(jsonb_agg(q.muted_seat ORDER BY q.muted_seat), '[]')
						FROM chat_mutes q WHERE q.match_id = m.id AND q.user_id = u.id)
				) ORDER BY m.created_at, m.id), '[]')
				FROM matches m
				LEFT JOIN match_seats p ON p.match_id = m.id AND p.user_id = u.id
				LEFT JOIN match_departures d ON d.match_id = m.id AND d.user_id = u.id
				LEFT JOIN match_results r ON r.match_id = p.match_id AND r.seat_no = p.seat_no
				WHERE p.user_id = u.id OR d.user_id = u.id OR m.host_user_id = u.id
					OR EXISTS (SELECT FROM chat_messages c WHERE c.match_id = m.id AND c.sender_user_id = u.id)
					OR EXISTS (SELECT FROM agent_grants g WHERE g.match_id = m.id AND g.user_id = u.id))
		))
		FROM users u WHERE u.id = $1`, id, exportedCalls).Scan(&document)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return document, wrap("export user", err)
}

// DeleteUser removes a player for ever, or returns ErrNotFound. Every table that refers to the
// player either loses its rows or forgets who it was, as its foreign key says.
//
// Matches go on for the other players: a bot takes over each seat. Only a match that is still in
// the lobby ends if the player was its host, because nobody else could start it.
func (s *Store) DeleteUser(ctx context.Context, id UserID) error {
	return wrap("delete user", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lock holds back anything new that refers to the player, such as joining a match.
		user, err := scanUser(tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			WITH cancelled AS (UPDATE matches SET status = 'cancelled' WHERE host_user_id = $1 AND status = 'lobby' RETURNING id)
			DELETE FROM agent_grants WHERE match_id IN (SELECT id FROM cancelled)`, id); err != nil {
			return err
		}
		// Hosts like to name a match after themselves. One who has left it is not its host any more.
		if _, err := tx.Exec(ctx, `
			UPDATE matches SET name = 'Renamed match'
			WHERE (host_user_id = $1 OR EXISTS (SELECT FROM match_departures d WHERE d.match_id = id AND d.user_id = $1))
				AND $2 <> '' AND strpos(lower(name), lower($2)) > 0`, id, user.DisplayName); err != nil {
			return err
		}
		// It comes before the seats lose the player, too.
		if err := forgetInTexts(ctx, tx, user); err != nil {
			return err
		}
		// In all matches, also those that have ended. It comes before the seats lose the player.
		if _, err := tx.Exec(ctx, `UPDATE match_seats SET last_seen_tick = NULL WHERE user_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE match_seats s SET user_id = NULL, controller = 'bot', bot_level = $2, joined_tick = NULL
			FROM matches m
			WHERE m.id = s.match_id AND s.user_id = $1 AND s.eliminated_tick IS NULL
				AND m.status NOT IN ('finished', 'cancelled')`, id, levelAfterLeaving); err != nil {
			return err
		}
		// Billing cancels subscriptions of deleted accounts at its next check, which is now due. The
		// new version makes a check that is already running start over and notice.
		if _, err := tx.Exec(ctx, `
			UPDATE checkouts SET next_check_at = now(), version = version + 1
			WHERE user_id = $1 AND plan_ref IS NOT NULL AND status NOT IN ('failed', 'expired')`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
		return err
	}))
}

// forgetInTexts removes the name and the email address of a player from what others have written about them to moderators, and the
// account from the audit trail. The events stay. A name that is misspelled, or that the player had before, cannot be found.
//
// A player chooses the name and can delete the account at any time. So a name like an ordinary word must not take that word out of
// everybody's evidence: only a whole word counts, and only in texts about people who have been in a match with this player. An
// email address is no such word, so it goes everywhere.
func forgetInTexts(ctx context.Context, tx pgx.Tx, user User) error {
	const (
		played = `SELECT match_id FROM match_seats WHERE user_id = $3 UNION SELECT match_id FROM match_departures WHERE user_id = $3`
		met    = `SELECT user_id FROM match_seats WHERE match_id IN (` + played + `)
			UNION SELECT user_id FROM match_departures WHERE match_id IN (` + played + `)`
	)
	for _, text := range []string{user.DisplayName, user.Email} {
		if text == "" {
			continue
		}
		word := `(?<![[:alnum:]_])` + regexp.QuoteMeta(text) + `(?![[:alnum:]_])`
		// What replaces a short name can be longer than it, and a text has a limit.
		for _, sql := range []string{
			`UPDATE player_reports SET details = left(regexp_replace(details, $1, '[deleted]', 'gi'), $2) WHERE details ~* $1
				AND ($4 OR reporter_id = $3 OR match_id IN (` + played + `) OR reported_id IN (` + met + `))`,
			`UPDATE sanctions SET reason = left(regexp_replace(reason, $1, '[deleted]', 'gi'), $2) WHERE reason ~* $1 AND ($4 OR user_id IN (` + met + `))`,
			`UPDATE sanction_appeals SET body = left(regexp_replace(body, $1, '[deleted]', 'gi'), $2) WHERE body ~* $1
				AND ($4 OR sanction_id IN (SELECT id FROM sanctions WHERE user_id IN (` + met + `)))`,
		} {
			if _, err := tx.Exec(ctx, sql, word, MaxModerationText, user.ID, text == user.Email); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE audit_events SET target = 'user:deleted' WHERE target = 'user:' || $1::text`, string(user.ID))
	return err
}
