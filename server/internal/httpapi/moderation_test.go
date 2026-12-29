package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	adminPath   = "/api/admin"
	missingUUID = "00000000-0000-4000-8000-000000000000"
)

// court is a site with two moderators and an admin, and a match of alice and bob that runs. Something of every kind is open about
// bob, all of it from that match.
type court struct {
	*site
	ids                              map[string]store.UserID
	match                            string
	report, signal, sanction, appeal string
}

func newCourt(t *testing.T) *court {
	t.Helper()
	s := newSite(t, "ming", "venice", "mali", "inca", "spain")
	c := &court{site: s, ids: map[string]store.UserID{}}
	for _, name := range []string{"alice", "bob", "mod", "judge", "root", "carol"} {
		c.ids[name] = s.signIn(name)
	}
	for name, role := range map[string]string{"mod": store.RoleModerator, "judge": store.RoleModerator, "root": store.RoleAdmin} {
		if err := s.store.SetRole(t.Context(), c.ids[name], role); err != nil {
			t.Fatal(err)
		}
	}
	c.match = c.newMatch("Friday game")
	c.exec("UPDATE matches SET status = 'running'")
	c.accuse("bob")
	return c
}

// newMatch makes a public match of alice and bob with two bots in the lobby.
func (c *court) newMatch(name string) string {
	c.t.Helper()
	id := fmt.Sprint(c.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"`+name+`","duration_days":7,"max_seats":5,"bots":["hard","easy"]}`)["id"])
	c.want(http.StatusOK, "bob", post, matchesPath+"/"+id+"/join", `{}`)
	return id
}

func (c *court) text(sql string, args ...any) string {
	c.t.Helper()
	var text string
	if err := c.pool.QueryRow(c.t.Context(), sql, args...).Scan(&text); err != nil {
		c.t.Fatal(err)
	}
	return text
}

// accuse writes something of every kind about a player, as from the match.
func (c *court) accuse(name string) {
	c.t.Helper()
	id := c.ids[name]
	c.report = c.text(`INSERT INTO player_reports (reporter_id, reported_id, match_id, reason, details)
		VALUES ($1, $2, $3, 'cheating', 'sees my army') RETURNING id::text`, c.ids["alice"], id, c.match)
	c.signal = c.text(`INSERT INTO cheat_signals (user_id, match_id, kind, weight, evidence)
		VALUES ($1, $2, 'one_sided_trades', 30, '{"partner_seat": 3}') RETURNING id::text`, id, c.match)
	c.sanction = c.text(`INSERT INTO sanctions (user_id, kind, reason, issued_by, ends_at)
		VALUES ($1, 'chat_mute', 'Insults', $2, now() + interval '1 day') RETURNING id::text`, id, c.ids["root"])
	c.appeal = c.text(`INSERT INTO sanction_appeals (sanction_id, body) VALUES ($1, 'I said nothing') RETURNING id::text`, c.sanction)
}

func (c *court) acquit() {
	c.t.Helper()
	for _, sql := range []string{"DELETE FROM player_reports", "DELETE FROM cheat_signals", "DELETE FROM sanctions"} {
		c.exec(sql)
	}
}

// call is one request to a route for moderators, with the status that a moderator gets who may do it.
type call struct {
	method, path, body string
	status             int
}

// calls has one for each route, by its pattern, about an account and what is open about it.
func (c *court) calls(account store.UserID) map[string]call {
	about := adminPath + "/cases/" + string(account)
	return map[string]call{
		"GET /api/admin/cases":                                  {get, adminPath + "/cases", "", http.StatusOK},
		"POST /api/admin/accounts/find":                         {post, adminPath + "/accounts/find", `{"name":"bob"}`, http.StatusOK},
		"GET /api/admin/cases/{account}":                        {get, about, "", http.StatusOK},
		"GET /api/admin/cases/{account}/matches/{id}":           {get, about + "/matches/" + c.match, "", http.StatusOK},
		"POST /api/admin/cases/{account}/sanctions":             {post, about + "/sanctions", `{"kind":"warning","reason":"Be kind","days":null}`, http.StatusNoContent},
		"POST /api/admin/cases/{account}/sanctions/{id}/lift":   {post, about + "/sanctions/" + c.sanction + "/lift", "", http.StatusNoContent},
		"POST /api/admin/cases/{account}/reports/{id}/decision": {post, about + "/reports/" + c.report + "/decision", `{"actioned":true}`, http.StatusNoContent},
		"POST /api/admin/cases/{account}/signals/review":        {post, about + "/signals/review", `{"signals":["` + c.signal + `"]}`, http.StatusNoContent},
		"POST /api/admin/cases/{account}/appeals/{id}/decision": {post, about + "/appeals/" + c.appeal + "/decision", `{"granted":false}`, http.StatusNoContent},
	}
}

// answer is all that a client gets, but the ID of the request.
func answer(rec *httptest.ResponseRecorder) string {
	header := rec.Header().Clone()
	header.Del("X-Request-Id")
	return fmt.Sprint(rec.Code, " ", header, " ", rec.Body)
}

func (c *court) seat(name string) {
	c.t.Helper()
	c.exec(`UPDATE match_seats SET user_id = $1, controller = 'human', bot_level = NULL
		WHERE match_id = $2 AND seat_no = (SELECT min(seat_no) FROM match_seats WHERE match_id = $2 AND controller = 'bot')`, c.ids[name], c.match)
}

// This is the check of the task P10-06. A moderator who has a seat in a match that goes on, or had one, gets the same answer from
// every route whether or not there is something about another player of it, byte for byte, and it is the one for an account that
// does not exist. A moderator without a seat gets in.
func TestModeratorWithASeatCannotOpenTheMatch(t *testing.T) {
	t.Parallel()
	for name, take := range map[string]func(c *court){
		"has a seat":       func(c *court) { c.seat("mod") },
		"while it pauses":  func(c *court) { c.seat("mod"); c.exec("UPDATE matches SET status = 'paused'") },
		"while it starts":  func(c *court) { c.seat("mod"); c.exec("UPDATE matches SET status = 'starting'") },
		"before it starts": func(c *court) { c.seat("mod"); c.exec("UPDATE matches SET status = 'lobby'") },
		"has lost": func(c *court) {
			c.seat("mod")
			c.exec("UPDATE match_seats SET eliminated_tick = 5, elimination = 'economic' WHERE user_id = $1", c.ids["mod"])
		},
		"has left": func(c *court) {
			c.exec("INSERT INTO match_departures (match_id, user_id, left_tick) VALUES ($1, $2, 5)", c.match, c.ids["mod"])
		},
		"the other one has left": func(c *court) {
			c.seat("mod")
			c.exec("UPDATE match_seats SET user_id = NULL, controller = 'bot', bot_level = 'easy' WHERE user_id = $1", c.ids["bob"])
			c.exec("INSERT INTO match_departures (match_id, user_id, left_tick) VALUES ($1, $2, 5)", c.match, c.ids["bob"])
		},
		"is an admin": func(c *court) {
			c.seat("mod")
			c.exec("UPDATE users SET role = 'admin' WHERE id = $1", c.ids["mod"])
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCourt(t)
			take(c)
			calls := c.calls(c.ids["bob"])
			if routes := NewModeration(nil, nil, nil).tools(); !slices.Equal(slices.Sorted(maps.Keys(routes)), slices.Sorted(maps.Keys(calls))) {
				t.Fatalf("the test calls %v, and there are %v", slices.Sorted(maps.Keys(calls)), slices.Sorted(maps.Keys(routes)))
			}
			ask := func(calls map[string]call) map[string]string {
				answers := map[string]string{}
				for pattern, x := range calls {
					answers[pattern] = answer(c.do("mod", x.method, x.path, x.body))
				}
				return answers
			}
			const events = "SELECT count(*)::text FROM audit_events WHERE target <> 'none' AND action <> 'role.set'"
			guilty := ask(calls)
			if got := c.text(events); got != "0" {
				t.Errorf("refused calls left %s events about an account", got)
			}
			// Nothing that was refused has changed anything.
			if got := c.text(`SELECT concat_ws(' ', (SELECT status FROM player_reports), (SELECT count(*) FROM cheat_signals WHERE reviewed_at IS NULL),
				(SELECT count(*) FROM sanctions WHERE lifted_at IS NULL), (SELECT status FROM sanction_appeals))`); got != "open 1 1 open" {
				t.Errorf("then there is %q", got)
			}
			nobody := ask(c.calls(missingUUID))
			c.acquit()
			innocent := ask(calls)
			for pattern := range calls {
				if guilty[pattern] != innocent[pattern] {
					t.Errorf("%s tells that there is something:\n%s\n%s", pattern, guilty[pattern], innocent[pattern])
				}
				if strings.Contains(pattern, "{account}") && guilty[pattern] != nobody[pattern] {
					t.Errorf("%s tells that there is such an account:\n%s\n%s", pattern, guilty[pattern], nobody[pattern])
				}
				if strings.Contains(guilty[pattern], string(c.ids["bob"])) || strings.Contains(guilty[pattern], c.match) || strings.Contains(guilty[pattern], "Friday") {
					t.Errorf("%s: %s", pattern, guilty[pattern])
				}
			}
			if got := guilty["GET /api/admin/cases"]; !strings.HasPrefix(got, "200 ") || !strings.HasSuffix(got, `{"cases":[]}`+"\n") {
				t.Errorf("the list is %s", got)
			}

			// It goes to a moderator without a seat.
			c.accuse("bob")
			for _, pattern := range []string{
				"GET /api/admin/cases", "POST /api/admin/accounts/find", "GET /api/admin/cases/{account}", "GET /api/admin/cases/{account}/matches/{id}",
				"POST /api/admin/cases/{account}/sanctions", "POST /api/admin/cases/{account}/reports/{id}/decision",
				"POST /api/admin/cases/{account}/signals/review", "POST /api/admin/cases/{account}/appeals/{id}/decision",
				"POST /api/admin/cases/{account}/sanctions/{id}/lift",
			} {
				x := c.calls(c.ids["bob"])[pattern]
				if rec := c.do("judge", x.method, x.path, x.body); rec.Code != x.status {
					t.Errorf("a moderator without a seat: %s answers %d %s", pattern, rec.Code, rec.Body)
				}
			}

			// After the end it opens to everybody.
			c.exec("UPDATE matches SET status = 'finished', finished_at = now()")
			for _, path := range []string{"/cases/" + string(c.ids["bob"]), "/cases/" + string(c.ids["bob"]) + "/matches/" + c.match} {
				c.want(http.StatusOK, "mod", get, adminPath+path, "")
			}
		})
	}
}

// A player who was reported in the lobby and left it before the start is in no match with the moderator who plays. The case is open
// to them, but not that report.
func TestCaseLeavesOutTheMatchOfTheModerator(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	c.accuse("carol") // Carol has no seat.
	c.exec("UPDATE users SET role = 'admin' WHERE id = $1", c.ids["mod"])
	account := c.ids["carol"]
	x := c.calls(account)
	for _, pattern := range []string{"GET /api/admin/cases/{account}/matches/{id}", "POST /api/admin/cases/{account}/reports/{id}/decision"} {
		c.must("judge", x[pattern])
	}
	c.seat("mod")
	c.acquit()
	c.accuse("carol")
	x = c.calls(account)
	first := c.want(http.StatusOK, "mod", get, x["GET /api/admin/cases/{account}"].path, "")
	if len(first["reports"].([]any)) != 0 || len(first["signals"].([]any)) != 0 || len(first["sanctions"].([]any)) != 1 {
		t.Errorf("the case is %v", first)
	}
	history, _ := json.Marshal(first["history"])
	if strings.Contains(string(history), c.match) || strings.Contains(string(history), "report.decide") {
		t.Errorf("the history tells of the match: %s", history)
	}
	for _, pattern := range []string{"GET /api/admin/cases/{account}/matches/{id}", "POST /api/admin/cases/{account}/reports/{id}/decision"} {
		c.refuse(http.StatusNotFound, "not_found", "mod", x[pattern].method, x[pattern].path, x[pattern].body)
	}
	review := x["POST /api/admin/cases/{account}/signals/review"]
	c.must("mod", review)
	if got := c.text("SELECT count(*)::text FROM cheat_signals WHERE reviewed_at IS NOT NULL"); got != "0" {
		t.Errorf("%s hidden signals were marked", got)
	}
	list := c.want(http.StatusOK, "mod", get, adminPath+"/cases", "")["cases"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["reports"] != 0.0 || list[0].(map[string]any)["signals"] != 0.0 || list[0].(map[string]any)["appeals"] != 1.0 {
		t.Errorf("the list counts %v", list)
	}
}

// must makes a call that must succeed.
func (c *court) must(player string, x call) {
	c.t.Helper()
	if rec := c.do(player, x.method, x.path, x.body); rec.Code != x.status {
		c.t.Errorf("%s %s as %s: %d %s", x.method, x.path, player, rec.Code, rec.Body)
	}
}

// A moderator who has opened a case cannot join the matches that it tells about, also not after losing the role.
func TestModeratorCannotJoinAMatchAfterOpeningTheCase(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	join := matchesPath + "/" + c.match + "/join"
	c.exec("INSERT INTO match_leases (match_id, owner, fencing_token, expires_at) VALUES ($1, 'server', 1, now() + interval '1 hour')", c.match)
	open := func(player string) int {
		return len(c.want(http.StatusOK, player, get, matchesPath, "")["open"].([]any))
	}
	about := c.calls(c.ids["bob"])["GET /api/admin/cases/{account}"]
	c.want(http.StatusOK, "mod", get, adminPath+"/cases", "") // The list alone bars nobody. It does not name the match.
	if open("mod") != 1 {
		t.Error("mod is not offered the match")
	}
	c.must("mod", about)
	c.must("mod", about)
	if open("mod") != 0 {
		t.Error("mod is offered the match")
	}
	c.refuse(http.StatusConflict, "inspected_match", "mod", post, join, `{}`)
	c.exec("UPDATE users SET role = 'player' WHERE id = $1", c.ids["mod"])
	c.refuse(http.StatusConflict, "inspected_match", "mod", post, join, `{}`)

	// Bob comes into a match later than the case was opened. Then nothing keeps the moderator from joining, and the case closes.
	c.must("judge", about)
	second := fmt.Sprint(c.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Another","duration_days":7,"max_seats":4}`)["id"])
	c.want(http.StatusOK, "bob", post, matchesPath+"/"+second+"/join", `{}`)
	c.want(http.StatusOK, "judge", post, matchesPath+"/"+second+"/join", `{}`)
	c.refuse(http.StatusNotFound, "not_found", "judge", about.method, about.path, "")
	// Leaving the lobby gives up the seat, so it opens again, and now that match is closed to the moderator.
	c.do("judge", http.MethodDelete, matchesPath+"/"+second+"/seat", "")
	c.must("judge", about)
	c.refuse(http.StatusConflict, "inspected_match", "judge", post, matchesPath+"/"+second+"/join", `{}`)
}

// A case also names a match that the player has left in the lobby, so the moderator cannot join that one either. One who is in it
// does not see that, and coming back must not tell.
func TestModeratorCannotJoinTheLobbyOfAReport(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	lobby := fmt.Sprint(c.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Another","duration_days":7,"max_seats":4}`)["id"])
	for _, table := range []string{"player_reports", "cheat_signals"} {
		c.exec("DELETE FROM match_inspections")
		c.acquit()
		c.match = lobby
		c.accuse("carol") // Carol has no seat.
		c.exec("DELETE FROM " + map[string]string{"player_reports": "cheat_signals", "cheat_signals": "player_reports"}[table])
		about := c.calls(c.ids["carol"])["GET /api/admin/cases/{account}"]
		join, seat := matchesPath+"/"+lobby+"/join", matchesPath+"/"+lobby+"/seat"

		c.want(http.StatusOK, "judge", post, join, `{}`)
		c.must("judge", about)
		c.do("judge", http.MethodDelete, seat, "")
		c.want(http.StatusOK, "judge", post, join, `{}`)
		c.do("judge", http.MethodDelete, seat, "")

		c.must("mod", about)
		c.refuse(http.StatusConflict, "inspected_match", "mod", post, join, `{}`)
	}
}

// Whoever is no moderator cannot tell a route from one that does not exist.
func TestAdminRoutesAreForModerators(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	c.exec("INSERT INTO sanctions (user_id, kind, reason) VALUES ($1, 'ban', 'x')", c.ids["judge"])
	none := map[string]string{}
	for _, method := range []string{get, post} {
		none[method] = answer(c.do("alice", method, adminPath+"/nonsense/"+missingUUID, `{}`))
		c.refuse(http.StatusNotFound, "not_found", "alice", method, adminPath+"/nonsense", `{}`)
		c.refuse(http.StatusNotFound, "not_found", "mod", method, adminPath+"/nonsense", `{}`)
		c.refuse(http.StatusUnauthorized, "not_signed_in", "", method, adminPath+"/nonsense", `{}`)
	}
	for pattern, x := range c.calls(c.ids["bob"]) {
		if got := answer(c.do("alice", x.method, x.path, x.body)); got != none[x.method] {
			t.Errorf("%s as a player: %s", pattern, got)
		}
		// With the wrong method too.
		other := map[string]string{get: post, post: get}[x.method]
		if got := answer(c.do("alice", other, x.path, x.body)); got != none[other] {
			t.Errorf("%s %s as a player: %s", other, x.path, got)
		}
		c.refuse(http.StatusUnauthorized, "not_signed_in", "", x.method, x.path, x.body)
		c.refuse(http.StatusUnauthorized, "not_signed_in", "judge", x.method, x.path, x.body) // Banned.
		if strings.Contains(pattern, "{account}") {
			c.refuse(http.StatusNotFound, "not_found", "mod", x.method, strings.Replace(x.path, string(c.ids["bob"]), "nonsense", 1), x.body)
			// A moderator has no case about themselves, and only an admin one about another moderator.
			c.refuse(http.StatusNotFound, "not_found", "mod", x.method, strings.Replace(x.path, string(c.ids["bob"]), string(c.ids["mod"]), 1), x.body)
			c.refuse(http.StatusNotFound, "not_found", "mod", x.method, strings.Replace(x.path, string(c.ids["bob"]), string(c.ids["root"]), 1), x.body)
		}
	}
	c.want(http.StatusOK, "root", get, adminPath+"/cases/"+string(c.ids["mod"]), "")
	if log := c.log.String(); strings.Contains(log, "sees my army") || !strings.Contains(log, `"route":"/api/admin/"`) {
		t.Errorf("log:\n%s", log)
	}
}

// The way of a case: a report, the case, the evidence, a sanction, the appeal and the end of it. Each step is in the audit trail.
func TestCase(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	c.acquit()
	bob := c.ids["bob"]
	reports := matchesPath + "/" + c.match + "/reports"
	c.must("alice", call{post, reports, `{"seat_no":4,"player":"bob","reason":"abuse","details":" Look\nat <b>this</b> \u202e"}`, http.StatusNoContent})
	c.exec("INSERT INTO cheat_signals (user_id, match_id, kind, weight, evidence) VALUES ($1, $2, 'no_rest', 40, '{\"hours\": 80}')", bob, c.match)
	c.exec(`INSERT INTO chat_messages (match_id, sender_seat, sender_user_id, recipient_seat, recipient_user_id, body) VALUES
		($1, 4, $2, NULL, NULL, 'to all'), ($1, 4, $2, 1, $3, 'to alice'), ($1, 4, $2, 2, NULL, 'to a bot'), ($1, 1, $3, 4, $2, 'from alice')`, c.match, bob, c.ids["alice"])
	c.exec(`INSERT INTO match_commands (match_id, seq, tick, seat_no, source, client_command_id, payload, ruleset_version, received_at) VALUES
		($1, 1, 5, 4, 'web', uuidv7(), 'SECRET', '1', now() - interval '1 day'), ($1, 2, 6, 4, 'web', uuidv7(), 'SECRET', '1', now()),
		($1, 3, 9, 4, 'web', uuidv7(), 'SECRET', '1', now()), ($1, 4, 9, 1, 'web', uuidv7(), 'SECRET', '1', now())`, c.match)

	list := c.want(http.StatusOK, "mod", get, adminPath+"/cases", "")["cases"].([]any)
	if len(list) != 1 {
		t.Fatalf("cases = %v", list)
	}
	first := list[0].(map[string]any)
	if first["account"] != string(bob) || first["name"] != "bob" || first["reports"] != 1.0 || first["signals"] != 1.0 || first["weight"] != 40.0 || first["appeals"] != 0.0 {
		t.Errorf("summary = %v", first)
	}
	if found := c.want(http.StatusOK, "mod", post, adminPath+"/accounts/find", `{"name":" B0B "}`); found["account"] != string(bob) {
		t.Errorf("found %v", found)
	}
	c.refuse(http.StatusNotFound, "not_found", "mod", post, adminPath+"/accounts/find", `{"name":"nobody"}`)
	c.refuse(http.StatusNotFound, "not_found", "mod", post, adminPath+"/accounts/find", `{"name":"\u0000"}`)

	about := adminPath + "/cases/" + string(bob)
	opened := c.want(http.StatusOK, "mod", get, about, "")
	report, signal := opened["reports"].([]any)[0].(map[string]any), opened["signals"].([]any)[0].(map[string]any)
	match := `{"id":"` + c.match + `","name":"Friday game","status":"running"}`
	c.equal("match of the report", report["match"], match)
	c.equal("match of the signal", signal["match"], match)
	if report["details"] != "Look at <b>this</b>" || report["reporter"] != "alice" || report["own"] != false || report["status"] != "open" || signal["kind"] != "no_rest" {
		t.Errorf("report %v, signal %v", report, signal)
	}
	if strings.Contains(fmt.Sprint(opened), "example.com") {
		t.Error("the case has an email address")
	}

	rec := c.do("mod", get, about+"/matches/"+c.match, "")
	var evidence map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &evidence); err != nil {
		t.Fatal(err)
	}
	commands := evidence["commands"].([]any)
	if len(commands) != 1 || commands[0].(map[string]any)["count"] != 2.0 || commands[0].(map[string]any)["first_tick"] != 6.0 || evidence["seat_no"] != 4.0 {
		t.Errorf("evidence = %v", evidence)
	}
	var lines []string
	for _, x := range evidence["chat"].([]any) {
		lines = append(lines, fmt.Sprint(x.(map[string]any)["text"], " ", x.(map[string]any)["private"]))
	}
	if !slices.Equal(lines, []string{"to all false", "to alice true"}) || strings.Contains(rec.Body.String(), "SECRET") {
		t.Errorf("chat = %v in %s", lines, rec.Body)
	}
	c.refuse(http.StatusNotFound, "not_found", "mod", get, about+"/matches/"+missingUUID, "")

	// Nothing else is accepted.
	for body, code := range map[string]string{
		`{"kind":"warning","reason":" "}`:               "invalid_text",
		`{"kind":"exile","reason":"x"}`:                 "invalid_sanction",
		`{"kind":"warning","reason":"x","days":3}`:      "invalid_sanction",
		`{"kind":"ban","reason":"x","days":3}`:          "invalid_sanction",
		`{"kind":"suspension","reason":"x"}`:            "invalid_sanction",
		`{"kind":"chat_mute","reason":"x","days":0}`:    "invalid_sanction",
		`{"kind":"suspension","reason":"x","days":366}`: "invalid_sanction",
		`{"kind":"unranked","reason":"x","days":-1}`:    "invalid_sanction",
	} {
		c.refuse(http.StatusUnprocessableEntity, code, "mod", post, about+"/sanctions", body)
	}
	reportPath := fmt.Sprint(about, "/reports/", report["id"], "/decision")
	for path, bodies := range map[string][]string{
		about + "/sanctions":      {`[]`},
		about + "/signals/review": {`[]`, `{}`, `{"signals":["x"]}`},
		reportPath:                {`[]`, `{}`},
		about + "/appeals/" + missingUUID + "/decision": {`[]`, `{}`},
	} {
		for _, body := range bodies {
			c.refuse(http.StatusBadRequest, "bad_request", "mod", post, path, body)
		}
	}
	c.refuse(http.StatusBadRequest, "bad_request", "mod", post, adminPath+"/accounts/find", `[]`)

	c.must("mod", call{post, about + "/sanctions", `{"kind":"suspension","reason":"Insults","days":7}`, http.StatusNoContent})
	c.must("mod", call{post, reportPath, `{"actioned":true}`, http.StatusNoContent})
	c.refuse(http.StatusConflict, "already_decided", "mod", post, reportPath, `{"actioned":false}`)
	c.must("mod", call{post, about + "/signals/review", fmt.Sprintf(`{"signals":["%s"]}`, signal["id"]), http.StatusNoContent})
	if list := c.want(http.StatusOK, "mod", get, adminPath+"/cases", "")["cases"].([]any); len(list) != 0 {
		t.Errorf("still open: %v", list)
	}

	// Bob is out at once, and learns why. He can appeal once.
	c.refuse(http.StatusUnauthorized, "not_signed_in", "bob", get, matchesPath, "")
	c.refuse(http.StatusUnauthorized, "not_signed_in", "bob", post, reports, `{"seat_no":1,"player":"alice","reason":"abuse"}`)
	own := c.want(http.StatusOK, "bob", get, "/api/account/sanctions", "")["sanctions"].([]any)
	if len(own) != 1 {
		t.Fatalf("sanctions = %v", own)
	}
	mine := own[0].(map[string]any)
	if mine["kind"] != "suspension" || mine["reason"] != "Insults" || mine["in_force"] != true || mine["appeal"] != nil || mine["ends_at"] == nil || mine["issued_by"] != nil {
		t.Errorf("told %v", mine)
	}
	appeal := fmt.Sprint("/api/account/sanctions/", mine["id"], "/appeal")
	c.refuse(http.StatusUnprocessableEntity, "invalid_text", "bob", post, appeal, `{"text":""}`)
	c.refuse(http.StatusUnprocessableEntity, "invalid_text", "bob", post, appeal, `{"text":"`+strings.Repeat("a", 2001)+`"}`)
	c.refuse(http.StatusBadRequest, "bad_request", "bob", post, appeal, `[]`)
	c.refuse(http.StatusNotFound, "not_found", "alice", post, appeal, `{"text":"x"}`)
	c.refuse(http.StatusNotFound, "not_found", "bob", post, "/api/account/sanctions/nonsense/appeal", `{"text":"x"}`)
	c.must("bob", call{post, appeal, `{"text":"` + strings.Repeat("明", 2000) + `"}`, http.StatusNoContent})
	c.refuse(http.StatusConflict, "already_appealed", "bob", post, appeal, `{"text":"x"}`)
	c.refuse(http.StatusUnauthorized, "not_signed_in", "", get, "/api/account/sanctions", "")

	opened = c.want(http.StatusOK, "judge", get, about, "")
	open := opened["sanctions"].([]any)[0].(map[string]any)["appeal"].(map[string]any)
	decision := fmt.Sprint(about, "/appeals/", open["id"], "/decision")
	if open["status"] != "open" || opened["status"] != "suspended" {
		t.Errorf("case = %v", opened)
	}
	c.refuse(http.StatusConflict, "own_sanction", "mod", post, decision, `{"granted":true}`)
	c.must("judge", call{post, decision, `{"granted":true}`, http.StatusNoContent})
	c.refuse(http.StatusConflict, "already_decided", "judge", post, decision, `{"granted":false}`)
	c.refuse(http.StatusConflict, "not_in_force", "judge", post, fmt.Sprint(about, "/sanctions/", mine["id"], "/lift"), "")
	c.want(http.StatusOK, "bob", get, matchesPath, "")

	rows, _ := c.pool.Query(t.Context(), `
		SELECT concat_ws(' ', coalesce(u.display_name, '-'), e.action, (e.target = 'user:' || $1::text)) FROM audit_events e LEFT JOIN users u ON u.id = e.actor_id
		WHERE e.action <> 'role.set' ORDER BY e.created_at, e.id`, string(bob))
	trail, err := pgx.CollectRows(rows, pgx.RowTo[string])
	want := []string{
		"mod cases.list f", "mod account.find t", "mod account.find f", "mod case.open t", "mod evidence.open t", "mod sanction.issue t", "mod report.decide t",
		"mod signals.review t", "mod cases.list f", "judge case.open t", "judge appeal.decide t",
	}
	if err != nil || !slices.Equal(trail, want) {
		t.Errorf("audit trail: %q, %v, want %q", trail, err, want)
	}
	history := c.want(http.StatusOK, "judge", get, about, "")["history"].([]any)
	if newest := history[0].(map[string]any); newest["action"] != "appeal.decide" || newest["actor"] != "judge" || newest["details"].(map[string]any)["status"] != "granted" {
		t.Errorf("history begins with %v", newest)
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	c.acquit()
	path := matchesPath + "/" + c.match + "/reports"
	const about = `{"seat_no":4,"player":"bob","reason":"cheating"}`
	for _, tt := range []struct {
		status             int
		code, player, body string
	}{
		{http.StatusBadRequest, "bad_request", "alice", `[]`},
		{http.StatusUnprocessableEntity, "invalid_reason", "alice", `{"seat_no":4,"player":"bob","reason":"ugly"}`},
		{http.StatusUnprocessableEntity, "invalid_text", "alice", `{"seat_no":4,"player":"bob","reason":"name","details":"` + strings.Repeat("a", 2001) + `"}`},
		{http.StatusNotFound, "not_found", "carol", about},                                             // She has no seat.
		{http.StatusNotFound, "not_found", "alice", `{"seat_no":2,"player":null,"reason":"cheating"}`}, // A bot.
		{http.StatusNotFound, "not_found", "alice", `{"seat_no":1,"player":"alice","reason":"cheating"}`},
		{http.StatusNotFound, "not_found", "alice", `{"seat_no":9,"player":"bob","reason":"cheating"}`},
		{http.StatusConflict, "seat_changed", "alice", `{"seat_no":4,"player":"carol","reason":"cheating"}`},
	} {
		c.refuse(tt.status, tt.code, tt.player, post, path, tt.body)
	}
	c.refuse(http.StatusNotFound, "not_found", "alice", post, matchesPath+"/nonsense/reports", about)
	c.refuse(http.StatusRequestEntityTooLarge, "too_large", "alice", post, path, `{"details":"`+strings.Repeat("a", maxTextBody)+`"}`)
	c.must("alice", call{post, path, about, http.StatusNoContent})
	// What became of the first one makes no difference.
	c.refuse(http.StatusConflict, "already_reported", "alice", post, path, about)
	c.exec("UPDATE player_reports SET status = 'dismissed'")
	c.refuse(http.StatusConflict, "already_reported", "alice", post, path, about)
	c.exec("UPDATE player_reports SET created_at = now() - interval '25 hours'")
	c.must("alice", call{post, path, about, http.StatusNoContent})

	c.exec("INSERT INTO player_reports (reporter_id, reported_id, reason) SELECT $1, $2, 'other' FROM generate_series(1, 10)", c.ids["bob"], c.ids["carol"])
	c.refuse(http.StatusTooManyRequests, "too_many_reports", "bob", post, path, `{"seat_no":1,"player":"alice","reason":"name"}`)

	// A moderator who plays reports like anybody else, and leaves the decision to another one.
	c.exec("DELETE FROM player_reports")
	c.exec("UPDATE users SET role = 'moderator' WHERE id = $1", c.ids["alice"])
	c.must("alice", call{post, path, about, http.StatusNoContent})
	c.exec("UPDATE matches SET status = 'finished', finished_at = now()")
	report := c.text("SELECT id::text FROM player_reports")
	c.refuse(http.StatusConflict, "own_report", "alice", post, adminPath+"/cases/"+string(c.ids["bob"])+"/reports/"+report+"/decision", `{"actioned":true}`)
	c.must("mod", call{post, adminPath + "/cases/" + string(c.ids["bob"]) + "/reports/" + report + "/decision", `{"actioned":false}`, http.StatusNoContent})
}

// A player who is not ranked loses the place in matches that end meanwhile, and nobody else moves up.
func TestUnrankedPlayer(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	c.acquit()
	c.exec("UPDATE matches SET status = 'finished', finished_at = now(), finished_tick = 9, ended_by = 'time', winner_seat = 4")
	c.exec("INSERT INTO match_results (match_id, seat_no, rank, economy_score, diplomacy_score, military_score) VALUES ($1, 4, 1, 9, 9, 9), ($1, 1, 2, 5, 5, 5)", c.match)
	ranks := func() string {
		var list []string
		for _, x := range c.want(http.StatusOK, "alice", get, matchesPath+"/"+c.match+"/results", "")["ranking"].([]any) {
			list = append(list, fmt.Sprint(x.(map[string]any)["seat_no"], ":", x.(map[string]any)["rank"]))
		}
		return strings.Join(list, " ")
	}
	if got := ranks(); got != "4:1 1:2" {
		t.Errorf("without a sanction: %s", got)
	}
	about := adminPath + "/cases/" + string(c.ids["bob"]) + "/sanctions"
	c.must("mod", call{post, about, `{"kind":"unranked","reason":"Fed by a friend","days":30}`, http.StatusNoContent})
	if got := ranks(); got != "4:1 1:2" {
		t.Errorf("a match from before: %s", got)
	}
	c.exec("UPDATE matches SET finished_at = now() + interval '1 day'")
	if got := ranks(); got != "1:2 4:<nil>" {
		t.Errorf("a match that ended meanwhile: %s", got)
	}
	c.exec("UPDATE matches SET finished_at = now() + interval '31 days'")
	if got := ranks(); got != "4:1 1:2" {
		t.Errorf("a match from after: %s", got)
	}
	c.exec("UPDATE matches SET finished_at = now() + interval '1 day'")
	c.must("mod", call{post, about + "/" + c.text("SELECT id::text FROM sanctions") + "/lift", "", http.StatusNoContent})
	if got := ranks(); got != "4:1 1:2" {
		t.Errorf("after the sanction was lifted: %s", got)
	}
}

// The database keeps the audit trail as it is, whatever a program asks of it.
func TestAuditTrailCannotBeChanged(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	for _, x := range c.calls(c.ids["bob"]) {
		c.do("mod", x.method, x.path, x.body)
	}
	const trail = "SELECT string_agg(e::text, ',' ORDER BY id) FROM audit_events e"
	before := c.text(trail)
	for _, sql := range []string{
		"DELETE FROM audit_events", "TRUNCATE audit_events", "UPDATE audit_events SET action = 'x'", `UPDATE audit_events SET details = '{"x": 1}'`,
		"UPDATE audit_events SET target = 'user:x'", "UPDATE audit_events SET created_at = now() + interval '1 day'",
		"UPDATE audit_events SET actor_id = '" + string(c.ids["alice"]) + "'",
	} {
		if _, err := c.pool.Exec(t.Context(), sql); err == nil {
			t.Errorf("%s was accepted", sql)
		}
	}
	if got := c.text(trail); got != before {
		t.Errorf("the trail has changed from %s to %s", before, got)
	}
	// An account that is deleted is forgotten, and the event stays.
	count := c.text("SELECT count(*)::text FROM audit_events")
	if err := errors.Join(c.store.DeleteUser(t.Context(), c.ids["bob"]), c.store.DeleteUser(t.Context(), c.ids["mod"])); err != nil {
		t.Fatal(err)
	}
	after := c.text(trail)
	if c.text("SELECT count(*)::text FROM audit_events") != count || strings.Contains(after, string(c.ids["bob"])) || strings.Contains(after, string(c.ids["mod"])) {
		t.Errorf("after the deletion: %s", after)
	}
}

// If the audit trail cannot be written, nothing happens.
func TestNothingWithoutTheAuditTrail(t *testing.T) {
	t.Parallel()
	c := newCourt(t)
	c.exec("ALTER TABLE audit_events ADD CONSTRAINT broken CHECK (action = 'role.set')")
	for pattern, x := range c.calls(c.ids["bob"]) {
		if rec := c.do("mod", x.method, x.path, x.body); rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"error":"internal"}`+"\n" {
			t.Errorf("%s: %d %s", pattern, rec.Code, rec.Body)
		}
	}
	if got := c.text(`SELECT concat_ws(' ', (SELECT status FROM player_reports), (SELECT count(*) FROM cheat_signals WHERE reviewed_at IS NULL),
		(SELECT count(*) FROM sanctions WHERE lifted_at IS NULL), (SELECT status FROM sanction_appeals), (SELECT count(*) FROM match_inspections))`); got != "open 1 1 open 0" {
		t.Errorf("then there is %q", got)
	}
	c.pool.Close()
	c.want(http.StatusInternalServerError, "bob", get, "/api/account/sanctions", "")
}
