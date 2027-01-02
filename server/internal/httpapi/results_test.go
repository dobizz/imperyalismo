package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(s.t.Context(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

// ranked is a row of the results as the client gets it.
func ranked(rank, seat int, player, you, bot, nation string, economy, diplomacy, military int, lost, tick string) string {
	controller := "human"
	if bot != "null" {
		controller = "bot"
	}
	return fmt.Sprintf(`{"bot_level":%s,"controller":"%s","diplomacy":%d,"economy":%d,"eliminated_tick":%s,"elimination":%s,"military":%d,`+
		`"nation":"%s","player":%s,"rank":%d,"seat_no":%d,"total":%d,"you":%s}`,
		bot, controller, diplomacy, economy, tick, lost, military, nation, player, rank, seat, economy+diplomacy+military, you)
}

func TestMatchResults(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice", "mali", "inca")
	s.signIn("alice")
	s.signIn("bob")
	carol := s.signIn("carol")
	s.signIn("eve")
	created := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Friday game","duration_days":7,"max_seats":4,"bots":["hard"]}`)
	path := matchesPath + "/" + fmt.Sprint(created["id"])
	results := path + "/results"
	s.refuse(http.StatusConflict, "no_results", "alice", get, results, "")
	s.refuse(http.StatusNotFound, "not_found", "bob", get, results, "") // The match itself is public now, but not the results.
	s.want(http.StatusOK, "bob", post, path+"/join", `{}`)
	s.want(http.StatusOK, "carol", post, path+"/join", `{}`)
	for seat, nation := range []string{"ming", "venice", "mali", "inca"} {
		s.exec("UPDATE match_seats SET nation_key = $1 WHERE seat_no = $2", nation, seat+1)
	}

	// While the match runs the answer is always the same, also if there were results already, which cannot be.
	s.exec("UPDATE matches SET status = 'running'")
	s.exec("UPDATE match_seats SET eliminated_tick = 700, elimination = 'diplomatic' WHERE seat_no = 3")
	before := s.do("bob", get, results, "")
	s.exec("INSERT INTO match_results (match_id, seat_no, rank, economy_score, diplomacy_score, military_score) SELECT id, 1, 1, 9, 9, 9 FROM matches")
	s.exec("UPDATE matches SET winner_seat = 1")
	for _, player := range []string{"alice", "bob", "carol"} {
		if now := s.do(player, get, results, ""); now.Code != http.StatusConflict || now.Body.String() != before.Body.String() {
			t.Errorf("%s gets %d %s", player, now.Code, now.Body)
		}
	}
	// A match that ended before there were results answers the same.
	s.exec("UPDATE matches SET status = 'finished'")
	if old := s.do("bob", get, results, ""); old.Code != http.StatusConflict || old.Body.String() != before.Body.String() {
		t.Errorf("an old match answers %d %s", old.Code, old.Body)
	}
	s.exec("DELETE FROM match_results")
	s.exec("UPDATE matches SET status = 'running', winner_seat = NULL")

	leases, err := s.store.ClaimMatches(t.Context(), "server", store.Ruleset{Version: "1", ContentHash: []byte{1}}, time.Minute, nil)
	if err != nil || len(leases) != 1 {
		t.Fatalf("claimed %+v, %v", leases, err)
	}
	if err := s.store.FinishMatch(t.Context(), leases[0], store.Results{
		Tick: 3_024_000, EndedBy: store.EndedByTime, Winner: 2,
		Ranking: []store.Rank{{Seat: 2, Rank: 1, Economy: 900, Diplomacy: 80, Military: 7}, {Seat: 1, Rank: 2, Economy: 500}, {Seat: 4, Rank: 3}, {Seat: 3, Rank: 4}},
		Losers:  []store.Elimination{{Seat: 4, Tick: 900, Route: store.EliminationResigned}},
		Events: []store.Event{
			{Tick: 700, Kind: store.EventAnnexation, Seat: 3, Other: 2}, {Tick: 800, Kind: store.EventClaim, Seat: 1, Other: 2, Province: "luzon"},
		},
		Days: []store.DayScore{{Tick: 432_000, Seat: 1, Total: 4}, {Tick: 432_000, Seat: 2, Total: 5}, {Tick: 864_000, Seat: 2, Total: 6}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.DeleteUser(t.Context(), carol); err != nil { // Seat 4.
		t.Fatal(err)
	}

	want := func(alice, bob string) string {
		return `{"days":[{"tick":432000,"totals":[{"seat_no":1,"total":4},{"seat_no":2,"total":5}]},{"tick":864000,"totals":[{"seat_no":2,"total":6}]}],` +
			`"duration_days":7,"end_tick":3024000,"ended_by":"time",` +
			`"events":[{"kind":"annexation","other_seat":2,"province":null,"seat_no":3,"tick":700},{"kind":"claim","other_seat":2,"province":"luzon","seat_no":1,"tick":800}],` +
			`"id":"` + fmt.Sprint(created["id"]) + `","name":"Friday game","ranking":[` +
			ranked(1, 2, "null", "false", `"hard"`, "venice", 900, 80, 7, "null", "null") + "," +
			ranked(2, 1, `"alice"`, alice, "null", "ming", 500, 0, 0, "null", "null") + "," +
			ranked(3, 4, "null", "false", "null", "inca", 0, 0, 0, `"resigned"`, "900") + "," +
			ranked(4, 3, `"bob"`, bob, "null", "mali", 0, 0, 0, `"diplomatic"`, "700") + `],"winner":2}`
	}
	s.equal("alice sees", s.want(http.StatusOK, "alice", get, results, ""), want("true", "false"))
	s.equal("bob, who has lost, sees", s.want(http.StatusOK, "bob", get, results, ""), want("false", "true"))

	// Everybody else learns no more than of a match that does not exist.
	outsider, missing := s.do("eve", get, results, ""), s.do("eve", get, missingMatch+"/results", "")
	if outsider.Code != http.StatusNotFound || outsider.Body.String() != missing.Body.String() {
		t.Errorf("an outsider gets %d %s, and for no match %s", outsider.Code, outsider.Body, missing.Body)
	}
	s.refuse(http.StatusUnauthorized, "not_signed_in", "", get, results, "")

	if m := s.want(http.StatusOK, "bob", get, path, ""); m["ended_by"] != "time" || m["winner"] != 2.0 {
		t.Errorf("the match says %v", m)
	}
	for player, n := range map[string]int{"alice": 1, "bob": 1, "eve": 0} {
		list := s.want(http.StatusOK, player, get, matchesPath, "")
		finished, _ := list["finished"].([]any)
		mine, _ := list["mine"].([]any)
		if len(finished) != n || len(mine) != 0 {
			t.Errorf("%s has the list %v", player, list)
		}
	}
}

func TestOldResultsNeedPremium(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice")
	alice := s.signIn("alice")
	s.signIn("eve")
	created := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Friday game","duration_days":7,"max_seats":2}`)
	path := matchesPath + "/" + fmt.Sprint(created["id"])
	s.exec("UPDATE matches SET status = 'finished', ended_by = 'nobody', finished_tick = 5, finished_at = now() - interval '30 days'")
	s.refuse(http.StatusForbidden, "premium_required", "alice", get, path+"/results", "")
	s.refuse(http.StatusNotFound, "not_found", "eve", get, path+"/results", "")
	s.want(http.StatusOK, "alice", get, path, "")
	if err := billing.NewEntitlements(s.store).Grant(t.Context(), alice, billing.NationPick, "test", time.Now().Add(-time.Hour), 0); err != nil {
		t.Fatal(err)
	}
	s.want(http.StatusOK, "alice", get, path+"/results", "")
}

func TestResultsWithoutADatabase(t *testing.T) {
	t.Parallel()
	s := newSite(t, "ming", "venice")
	s.signIn("alice")
	created := s.want(http.StatusCreated, "alice", post, matchesPath, `{"name":"Friday game","duration_days":7,"max_seats":2}`)
	s.exec("UPDATE matches SET status = 'finished', ended_by = 'nobody', finished_tick = 5")
	s.exec("DROP TABLE match_daily_scores")
	s.refuse(http.StatusInternalServerError, "internal", "alice", get, matchesPath+"/"+fmt.Sprint(created["id"])+"/results", "")
}
