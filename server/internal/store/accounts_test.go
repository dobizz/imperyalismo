package store_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// played is a database in which alice and bob have used everything that exists.
type played struct {
	pool       *pgxpool.Pool
	store      *store.Store
	alice, bob store.User
	// The IDs of the matches by name.
	matches map[string]string
}

func newPlayed(t *testing.T) *played {
	t.Helper()
	pool := storetest.New(t)
	p := &played{pool: pool, store: store.New(pool), matches: map[string]string{}}
	p.alice, p.bob = signIn(t, p.store, "alice-subject"), signIn(t, p.store, "bob-subject")
	now := time.Now()
	for user, name := range map[store.UserID]string{p.alice.ID: "Lapulapu", p.bob.ID: "Magellan"} {
		if err := errors.Join(
			p.store.SetDisplayName(t.Context(), user, name),
			p.store.CreateSession(t.Context(), user, []byte("secret of "+name), "Browser of "+name, now.Add(time.Hour)),
			p.store.GrantEntitlement(t.Context(), store.Entitlement{User: user, Key: "nation_pick", Source: "test", StartsAt: now}),
		); err != nil {
			t.Fatal(err)
		}
	}
	for user, name := range map[store.UserID]string{p.alice.ID: "her", p.bob.ID: "his"} {
		p.exec(t, `
			WITH sold AS (
				INSERT INTO checkouts (user_id, provider, provider_ref, product_key, plan_ref, amount_minor, currency, status)
				VALUES ($1, 'test', $2 || '-subscription', 'premium', 'P-1', 599, 'USD', 'paid'),
					($1, 'test', $2 || '-purchase', 'flag', NULL, 100, 'USD', 'paid')
				RETURNING *
			), subscribed AS (
				INSERT INTO subscriptions (checkout_id, user_id, provider, provider_ref, plan_key, status, current_period_end)
				SELECT id, user_id, provider, provider_ref, product_key, 'active', now() FROM sold WHERE plan_ref IS NOT NULL
			)
			INSERT INTO purchases (checkout_id, user_id, provider, provider_ref, product_key, amount_minor, currency, status, starts_at)
			SELECT id, user_id, provider, provider_ref, product_key, amount_minor, currency, 'paid', now()
			FROM sold WHERE plan_ref IS NULL`, user, name)
	}
	for _, m := range []struct {
		name, status string
		host         store.UserID
	}{
		{"LAPULAPU's war", "running", p.alice.ID},
		{"Old war", "finished", p.alice.ID},
		{"Her lobby", "lobby", p.alice.ID},
		{"His lobby", "lobby", p.bob.ID},
		{"His pause", "paused", p.bob.ID},
	} {
		var id string
		if err := pool.QueryRow(t.Context(), `
			INSERT INTO matches (name, status, host_user_id, ruleset_version, content_hash, seed)
			VALUES ($1, $2, $3, '1', '\x00', 'seed-seed-seed-seed') RETURNING id`, m.name, m.status, m.host).Scan(&id); err != nil {
			t.Fatal(err)
		}
		p.matches[m.name] = id
		p.exec(t, `
			INSERT INTO match_seats (match_id, seat_no, user_id, controller, nation_key, picked)
			VALUES ($1, 1, $2, 'human', 'ming', true), ($1, 2, $3, 'human', 'venice', false)`, id, p.alice.ID, p.bob.ID)
		p.exec(t, `
			INSERT INTO match_commands (match_id, seq, tick, seat_no, source, client_command_id, payload, ruleset_version)
			VALUES ($1, 1, 5, 1, 'web', uuidv7(), 'march', '1')`, id)
		p.exec(t, `
			INSERT INTO match_snapshots (match_id, tick, last_seq, ruleset_version, state_hash, state)
			VALUES ($1, 5, 1, '1', 'hash', 'world')`, id)
		p.exec(t, `
			INSERT INTO chat_messages (match_id, sender_seat, sender_user_id, recipient_seat, recipient_user_id, body)
			VALUES ($1, 1, $2, 2, $3, 'from her'), ($1, 2, $3, 1, $2, 'from him')`, id, p.alice.ID, p.bob.ID)
		p.exec(t, "INSERT INTO chat_mutes (match_id, user_id, muted_seat) VALUES ($1, $2, 2)", id, p.alice.ID)
		p.exec(t, `
			WITH granted AS (
				INSERT INTO agent_grants (user_id, match_id, client_id, scopes)
				VALUES ($2, $1, 'her-agent', '{game:read}'), ($3, $1, 'his-agent', '{game:read}') RETURNING id, scopes
			) INSERT INTO agent_grant_events (grant_id, action, scopes) SELECT id, 'granted', scopes FROM granted`, id, p.alice.ID, p.bob.ID)
		p.exec(t, `
			INSERT INTO agent_requests (grant_id, client_command_id, payload, shown, expires_at)
			SELECT id, uuidv7(), 'secret', jsonb_build_object('by', client_id), now() FROM agent_grants WHERE match_id = $1`, id)
	}
	p.exec(t, `
		INSERT INTO match_results (match_id, seat_no, rank, economy_score, diplomacy_score, military_score)
		VALUES ($1, 1, 1, 700, 20, 1), ($1, 2, 2, 600, 5, 5)`, p.matches["Old war"])
	p.exec(t, "UPDATE matches SET finished_tick = 90, ended_by = 'time', winner_seat = 1 WHERE id = $1", p.matches["Old war"])
	p.exec(t, "INSERT INTO match_events (match_id, event_no, tick, kind, seat_no, other_seat) VALUES ($1, 1, 7, 'embargo', 1, 2)", p.matches["Old war"])
	p.exec(t, `
		INSERT INTO match_daily_scores (match_id, seat_no, tick, total_score)
		VALUES ($1, 1, 90, 721), ($1, 1, 50, 700), ($1, 2, 50, 611)`, p.matches["Old war"])
	p.exec(t, "UPDATE match_seats SET last_seen_tick = 40 + seat_no")
	for _, pair := range [][2]store.UserID{{p.alice.ID, p.bob.ID}, {p.bob.ID, p.alice.ID}} {
		p.exec(t, "INSERT INTO cheat_signals (user_id, match_id, kind, weight, evidence) VALUES ($1, $2, 'no_rest', 40, '{}')", pair[0], p.matches["Old war"])
		p.exec(t, `INSERT INTO player_reports (reporter_id, reported_id, match_id, reason, details)
			VALUES ($1, $2, $3, 'abuse', 'LAPULAPU, whom I know as alice-subject@example.com, and MAGELLAN')`, pair[0], pair[1], p.matches["Old war"])
		p.exec(t, `
			WITH issued AS (INSERT INTO sanctions (user_id, kind, reason, issued_by) VALUES ($1, 'warning', 'rude to Lapulapu and Magellan', $2) RETURNING id)
			INSERT INTO sanction_appeals (sanction_id, body, status, decided_at, decided_by)
			SELECT id, 'lapulapu and Magellan began', 'rejected', now(), $2 FROM issued`, pair[0], pair[1])
		p.exec(t, "INSERT INTO audit_events (actor_id, action, target) VALUES ($1::uuid, 'case.open', 'user:' || $2::text)", pair[0], pair[1])
		p.exec(t, "INSERT INTO match_inspections (match_id, user_id) VALUES ($1, $2)", p.matches["Old war"], pair[0])
	}
	for _, user := range []store.UserID{p.alice.ID, p.bob.ID} {
		if err := p.store.SaveAlertSettings(t.Context(), user, store.AlertSettings{Email: []string{store.AlertWar}, TimeZone: "Asia/Manila"}); err != nil {
			t.Fatal(err)
		}
	}
	p.exec(t, "UPDATE match_seats SET eliminated_tick = 4, elimination = 'military' WHERE match_id = $1 AND seat_no = 1", p.matches["His pause"])
	return p
}

func (p *played) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := p.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// tablesHolding returns the tables with a row that has the text in any column, of any type. It asks
// the database which tables exist, so it covers those that later migrations add.
func (p *played) tablesHolding(t *testing.T, text string) []string {
	t.Helper()
	rows, err := p.pool.Query(t.Context(), `
		SELECT format('%I.%I', n.nspname, c.relname)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) < 10 {
		t.Fatalf("tables = %v, %v", tables, err)
	}
	return slices.DeleteFunc(tables, func(table string) bool {
		var found bool
		// A row as JSON shows binary columns in hexadecimal.
		if err := p.pool.QueryRow(t.Context(), `
			SELECT EXISTS (SELECT FROM `+table+` t
			WHERE strpos(lower(to_jsonb(t)::text), $1) > 0 OR strpos(to_jsonb(t)::text, $2) > 0)`,
			strings.ToLower(text), hex.EncodeToString([]byte(text))).Scan(&found); err != nil {
			t.Fatal(err)
		}
		return !found
	})
}

func TestDeleteUserLeavesNoTrace(t *testing.T) {
	t.Parallel()
	p := newPlayed(t)
	traces := map[string][]string{
		"alice-subject@example.com": {"public.player_reports", "public.users"},
		"Lapulapu":                  {"public.matches", "public.player_reports", "public.sanction_appeals", "public.sanctions", "public.sessions", "public.users"},
		"alice-subject":             {"public.player_reports", "public.user_identities", "public.users"},
		string(p.alice.ID): {
			"public.agent_grants", "public.alert_marks", "public.alert_settings", "public.audit_events", "public.chat_messages", "public.chat_mutes", "public.cheat_signals", "public.checkouts", "public.entitlements",
			"public.match_inspections", "public.match_seats", "public.matches", "public.player_reports", "public.purchases", "public.sanction_appeals", "public.sanctions", "public.sessions", "public.subscriptions", "public.user_identities", "public.users",
		},
	}
	for text, want := range traces {
		if got := p.tablesHolding(t, text); !slices.Equal(got, want) {
			t.Errorf("before: %q is in %v, want %v", text, got, want)
		}
	}
	if err := p.store.DeleteUser(t.Context(), p.alice.ID); err != nil {
		t.Fatal(err)
	}
	for text := range traces {
		if got := p.tablesHolding(t, text); len(got) != 0 {
			t.Errorf("after: %q is still in %v", text, got)
		}
	}
	var hers, his int // Also in the matches in which no bot took her seat.
	if err := p.pool.QueryRow(t.Context(), `
		SELECT count(last_seen_tick) FILTER (WHERE seat_no = 1), count(last_seen_tick) FILTER (WHERE seat_no = 2)
		FROM match_seats`).Scan(&hers, &his); err != nil || hers != 0 || his != 5 {
		t.Errorf("the last visit is known of %d of her seats and %d of his, %v", hers, his, err)
	}
	// Those in which she is not meant stay, with the rest of the text.
	if got := p.tablesHolding(t, "Magellan"); !slices.Equal(got, []string{"public.player_reports", "public.sanction_appeals", "public.sanctions", "public.sessions", "public.users"}) {
		t.Errorf("the other player is in %v", got)
	}
	wantErr(t, "deleting twice", p.store.DeleteUser(t.Context(), p.alice.ID), store.ErrNotFound)
	if again := signIn(t, p.store, "alice-subject"); again.ID == p.alice.ID || again.DisplayName != "" {
		t.Errorf("signing in again gave %+v, want a new account", again)
	}
}

func TestMatchesOutliveADeletedPlayer(t *testing.T) {
	t.Parallel()
	p := newPlayed(t)
	if err := p.store.DeleteUser(t.Context(), p.alice.ID); err != nil {
		t.Fatal(err)
	}
	// The other players keep the results.
	if r, err := p.store.Results(t.Context(), store.MatchID(p.matches["Old war"])); err != nil || r.Winner != 1 || len(r.Ranking) != 2 ||
		len(r.Events) != 1 || len(r.Days) != 3 {
		t.Errorf("results %+v, %v", r, err)
	}
	const load = `
		SELECT m.name, m.status, coalesce(m.host_user_id::text, ''), s.controller, coalesce(s.bot_level, ''), s.nation_key,
			o.controller, o.user_id::text,
			(SELECT count(*) FROM match_commands c WHERE c.match_id = m.id AND c.payload = 'march' AND c.seat_no = 1),
			(SELECT count(*) FROM match_snapshots n WHERE n.match_id = m.id AND n.state = 'world')
		FROM matches m
		JOIN match_seats s ON s.match_id = m.id AND s.seat_no = 1 AND s.user_id IS NULL
		JOIN match_seats o ON o.match_id = m.id AND o.seat_no = 2
		WHERE m.id = $1`
	type match struct{ Name, Status, Host, Controller, Level, Nation, Other, OtherUser string }
	bob := string(p.bob.ID)
	for name, want := range map[string]match{
		// She was the host of this running match, and it bore her name.
		"LAPULAPU's war": {"Renamed match", "running", "", "bot", "medium", "ming", "human", bob},
		"Old war":        {"Old war", "finished", "", "human", "", "ming", "human", bob},
		"Her lobby":      {"Her lobby", "cancelled", "", "human", "", "ming", "human", bob},
		"His lobby":      {"His lobby", "lobby", bob, "bot", "medium", "ming", "human", bob},
		// Her nation was already gone, so no bot has anything to play.
		"His pause": {"His pause", "paused", bob, "human", "", "ming", "human", bob},
	} {
		var got match
		var commands, snapshots int
		if err := p.pool.QueryRow(t.Context(), load, p.matches[name]).Scan(&got.Name, &got.Status, &got.Host, &got.Controller,
			&got.Level, &got.Nation, &got.Other, &got.OtherUser, &commands, &snapshots); err != nil {
			t.Errorf("%s does not load: %v", name, err)
			continue
		}
		if got != want || commands != 1 || snapshots != 1 {
			t.Errorf("%s = %+v with %d commands and %d snapshots, want %+v", name, got, commands, snapshots, want)
		}
	}
}

// Money that moved stays on record, without saying whose it was.
func TestSalesOutliveADeletedPlayer(t *testing.T) {
	t.Parallel()
	p := newPlayed(t)
	if err := p.store.DeleteUser(t.Context(), p.alice.ID); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := p.pool.QueryRow(t.Context(), `
		SELECT string_agg(concat_ws(' ', provider_ref, user_id IS NULL, next_check_at <= now(), version), ', ' ORDER BY provider_ref)
		FROM checkouts`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	// Only her subscription has to be looked at, to cancel it.
	if want := "her-purchase t 0, her-subscription t t 1, his-purchase f 0, his-subscription f 0"; got != want {
		t.Errorf("checkouts = %s, want %s", got, want)
	}
	if got := p.tablesHolding(t, "her-"); !slices.Equal(got, []string{"public.checkouts", "public.purchases", "public.subscriptions"}) {
		t.Errorf("her sales are in %v", got)
	}
}

// Deleting an account fails if a table refers to it in any other way, also one added later.
func TestEveryReferenceToAUserAllowsDeletion(t *testing.T) {
	t.Parallel()
	rows, err := storetest.New(t).Query(t.Context(), `
		SELECT conrelid::regclass || ' ' || conname FROM pg_constraint
		WHERE contype = 'f' AND confrelid = 'users'::regclass AND confdeltype NOT IN ('c', 'n')`)
	if err != nil {
		t.Fatal(err)
	}
	if bad, err := pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(bad) > 0 {
		t.Errorf("these need ON DELETE CASCADE or SET NULL: %v, %v", bad, err)
	}
}

func TestDeleteUserWithoutAName(t *testing.T) {
	t.Parallel()
	s := store.New(storetest.New(t))
	user := signIn(t, s, "new")
	if err := s.DeleteUser(t.Context(), user.ID); err != nil {
		t.Error(err)
	}
}

func TestDeleteUserChangesNothingWhenItFails(t *testing.T) {
	t.Parallel()
	// A new rule in the database makes each step fail in turn.
	for _, broken := range []string{
		"ALTER TABLE matches ADD CHECK (status <> 'cancelled')",
		"ALTER TABLE matches ADD CHECK (name <> 'Renamed match')",
		"ALTER TABLE match_seats ADD CHECK (controller <> 'bot')",
		"ALTER TABLE checkouts ADD CHECK (version = 0)",
		"ALTER TABLE player_reports ADD CHECK (details NOT LIKE '%[deleted]%')",
		"ALTER TABLE audit_events ADD CHECK (target <> 'user:deleted')",
		"CREATE TABLE extra (user_id uuid REFERENCES users); INSERT INTO extra SELECT id FROM users",
	} {
		p := newPlayed(t)
		p.exec(t, broken)
		if err := p.store.DeleteUser(t.Context(), p.alice.ID); err == nil {
			t.Errorf("%s: deletion succeeded", broken)
		}
		if got, err := p.store.User(t.Context(), p.alice.ID); err != nil || got.DisplayName != "Lapulapu" {
			t.Errorf("%s: account = %+v, %v", broken, got, err)
		}
		var seats int
		if err := p.pool.QueryRow(t.Context(), "SELECT count(*) FROM match_seats WHERE user_id = $1", p.alice.ID).Scan(&seats); err != nil || seats != 5 {
			t.Errorf("%s: %d seats left, %v", broken, seats, err)
		}
	}
}

func TestExportUser(t *testing.T) {
	t.Parallel()
	p := newPlayed(t)
	p.exec(t, "UPDATE sanctions SET reason = 'rude'")
	p.exec(t, "UPDATE sanction_appeals SET body = 'not so'")
	document, err := p.store.ExportUser(t.Context(), p.alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Account    struct{ Email string }
		Identities []struct{ Issuer, Subject string }
		Sessions   []struct {
			UserAgent string `json:"user_agent"`
		}
		Entitlements []struct{ Key string }
		Checkouts    []struct {
			Ref string `json:"provider_ref"`
		}
		Subscriptions []struct {
			Plan string `json:"plan_key"`
		}
		Purchases []struct {
			Product string `json:"product_key"`
		}
		Sanctions []struct {
			Kind, Reason string
			Appeal       struct{ Body, Status string }
		}
		Alerts struct {
			Email    []string `json:"email_kinds"`
			TimeZone string   `json:"time_zone"`
			Matches  []struct{ Tick int }
		}
		Matches []struct {
			Name string
			Host bool
			Seat struct {
				Nation   string `json:"nation_key"`
				LastSeen int    `json:"last_seen_tick"`
			}
			Result      *struct{ Rank int }
			DailyScores []struct {
				Tick  int
				Total int `json:"total_score"`
			} `json:"daily_scores"`
			ChatMessages []struct{ Body string } `json:"chat_messages"`
			Agents       []struct {
				Client   string `json:"client_id"`
				History  []struct{ Action string }
				Requests []struct{ Shown struct{ By string } }
			} `json:"agent_grants"`
			MutedSeats []int `json:"muted_seats"`
		}
	}
	if err := json.Unmarshal(document, &got); err != nil {
		t.Fatal(err)
	}
	if got.Account.Email != "alice-subject@example.com" || len(got.Identities) != 1 || got.Identities[0].Subject != "alice-subject" ||
		len(got.Sessions) != 1 || got.Sessions[0].UserAgent != "Browser of Lapulapu" ||
		len(got.Entitlements) != 1 || got.Entitlements[0].Key != "nation_pick" || len(got.Matches) != 5 {
		t.Fatalf("export = %s", document)
	}
	if len(got.Checkouts) != 2 || len(got.Subscriptions) != 1 || got.Subscriptions[0].Plan != "premium" ||
		len(got.Purchases) != 1 || got.Purchases[0].Product != "flag" {
		t.Errorf("sales = %+v, %+v, %+v", got.Checkouts, got.Subscriptions, got.Purchases)
	}
	// Her own words, and what she was told. Who decided is not in it, as below.
	if len(got.Sanctions) != 1 || got.Sanctions[0].Kind != "warning" || got.Sanctions[0].Reason != "rude" || got.Sanctions[0].Appeal.Body != "not so" || got.Sanctions[0].Appeal.Status != "rejected" {
		t.Errorf("sanctions = %+v", got.Sanctions)
	}
	if a := got.Alerts; !slices.Equal(a.Email, []string{"war"}) || a.TimeZone != "Asia/Manila" || len(a.Matches) != 2 || strings.Contains(string(document), "stop_token") {
		t.Errorf("alerts = %+v", a)
	}
	if m := got.Matches[1]; m.Name != "Old war" || !m.Host || m.Seat.Nation != "ming" || m.Seat.LastSeen != 41 || m.Result == nil || m.Result.Rank != 1 ||
		len(m.ChatMessages) != 1 || m.ChatMessages[0].Body != "from her" ||
		!slices.Equal(m.MutedSeats, []int{2}) || len(m.Agents) != 1 || m.Agents[0].Client != "her-agent" ||
		len(m.Agents[0].History) != 1 || m.Agents[0].History[0].Action != "granted" ||
		len(m.Agents[0].Requests) != 1 || m.Agents[0].Requests[0].Shown.By != "her-agent" {
		t.Errorf("finished match = %+v", m)
	}
	// Those of her nation, and of no other.
	if days := got.Matches[1].DailyScores; len(days) != 2 || days[0].Tick != 50 || days[0].Total != 700 || days[1].Total != 721 {
		t.Errorf("daily scores = %+v", days)
	}
	if got.Matches[3].Host {
		t.Error("she is said to host his lobby")
	}
	for what, secret := range map[string]string{
		"the other player": string(p.bob.ID), "his name": "Magellan", "his messages": "from him", "his nation": "venice", "his sales and agents": "his-",
		"a session token": hex.EncodeToString([]byte("secret of")), "who judged her": "ed_by", "a seed": hex.EncodeToString([]byte("seed")), "the name of a seed": "seed",
	} {
		if strings.Contains(string(document), secret) {
			t.Errorf("the export has %s", what)
		}
	}

	// A player who has only signed in gets empty lists.
	document, err = p.store.ExportUser(t.Context(), signIn(t, p.store, "new").ID)
	var fresh map[string]any
	if err := errors.Join(err, json.Unmarshal(document, &fresh)); err != nil {
		t.Fatal(err)
	}
	if list, ok := fresh["matches"].([]any); !ok || len(list) != 0 {
		t.Errorf("export of a new player = %s", document)
	}
	_, err = p.store.ExportUser(t.Context(), unknownUser)
	wantErr(t, "unknown user", err, store.ErrNotFound)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = p.store.ExportUser(ctx, p.alice.ID)
	wantErr(t, "cancelled", err, context.Canceled)
	wantErr(t, "cancelled", p.store.DeleteUser(ctx, p.alice.ID), context.Canceled)
}
