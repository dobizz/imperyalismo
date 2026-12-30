package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// The guide of web/src/features/tutorial tells the player to give these orders. They must work whatever the seed is, one after
// the other or all at once, and the nation must be none the worse for it.
func TestTheTutorialCanBeFinishedWithAnySeed(t *testing.T) {
	t.Parallel()
	set, err := loadContent(testConfig().ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		m, err := trial.New(trial.Config{
			Content: set, Seed: fmt.Appendf(nil, "tutorial, seed number %04d...", i), Days: 7, EndTick: 2 * 432_000,
			Seats: []trial.Seat{{Nation: lobby.TutorialSeats[0]}, {Nation: lobby.TutorialSeats[1], Level: "easy", Brain: planner.New}},
		})
		if err != nil {
			t.Fatal(err)
		}
		step := func(until kernel.Tick) {
			t.Helper()
			for m.Tick() < until {
				if err := m.Step(); err != nil {
					t.Fatal(err)
				}
			}
		}
		view := func() *pb.ViewSnapshot {
			t.Helper()
			feed, ok := m.Feed(1)
			if !ok {
				t.Fatal("the player has no nation")
			}
			return proto.CloneOf(feed.Next()).GetViewSnapshot()
		}
		step(1)
		start := view()
		if g := start.GetEconomy().GetGovernance(); g.GetLoad() > g.GetCapacity() {
			t.Errorf("seed %d: load %d of %d at the start", i, g.GetLoad(), g.GetCapacity())
		}
		at := slices.IndexFunc(start.GetEconomy().GetProvinces(), func(p *pb.ProvinceEconomy) bool {
			return p.GetFreeSlots() > 0 && slices.ContainsFunc(p.GetCanBuild(), func(b *pb.BuildingChoice) bool { return b.GetBuilding() == "grain_farm" })
		})
		if at < 0 {
			t.Fatalf("seed %d: no place for a farm", i)
		}
		const capital = "london"
		orders := []*pb.Command{
			{Intention: &pb.Command_QueueBuilding{QueueBuilding: &pb.QueueBuilding{Province: start.GetEconomy().GetProvinces()[at].GetProvince(), Building: "grain_farm", Good: "grain"}}},
			{Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{Side: pb.OfferSide_OFFER_SIDE_BUY, Good: "timber", Quantity: 10_000, Price: 1_000}}},
			{Intention: &pb.Command_QueueBuilding{QueueBuilding: &pb.QueueBuilding{Province: capital, Building: "sawmill"}}},
			{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: capital, Unit: "archers"}}},
			{Intention: &pb.Command_SetReserve{SetReserve: &pb.SetReserve{Good: "grain", Amount: 500_000}}},
		}
		for n, order := range orders {
			payload, err := proto.Marshal(order)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Submit(1, kernel.CommandID{1, byte(n)}, payload); err != nil {
				t.Fatal(err)
			}
		}
		accepted := 0
		for until := m.Tick() + 20; m.Tick() < until; {
			step(m.Tick() + 1)
			for _, o := range m.Outcomes() {
				if o.Seat == 1 && o.Result == kernel.Accepted {
					accepted++
				}
			}
		}
		if accepted != len(orders) {
			t.Fatalf("seed %d: %d of %d orders were accepted", i, accepted, len(orders))
		}

		// The rest comes true while the player reads, or later: timber within the hour, and then the lumber for the archers.
		step(90 * 300)
		after := view()
		if len(after.GetMarket().GetOwnOffers()) != 0 {
			t.Errorf("seed %d: nobody has sold any timber", i)
		}
		if n := len(after.GetUnits()); !slices.ContainsFunc(after.GetUnits(), func(u *pb.Unit) bool { return u.GetOwner() == "england" && u.GetType() == "archers" }) {
			t.Errorf("seed %d: no archers among %d units", i, n)
		}
		if f := after.GetEconomy().GetFinances(); f.GetMoney() <= 0 {
			t.Errorf("seed %d: %v", i, f)
		}
	}
}

// A tutorial on the whole server: it runs, the bot plays in it, and it stops for good when the player ends it.
func TestATutorialRunsUntilItsPlayerEndsIt(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	data := store.New(pool)
	a, stop := withDatabase(t, pool, slog.New(slog.DiscardHandler))
	defer stop()
	alice := newBrowser(t, data, a.public.listener.Addr().String(), "alice")
	begin := func() (id store.MatchID) {
		t.Helper()
		status, body := alice.ask(http.MethodPost, "/tutorial", "")
		var answer struct{ ID store.MatchID }
		if err := json.Unmarshal(body, &answer); err != nil || status != http.StatusOK {
			t.Fatalf("%d %s, %v", status, body, err)
		}
		eventually(t, "the tutorial to run", func() bool { _, ok := a.matches.Match(answer.ID); return ok })
		return answer.ID
	}
	id := begin()
	view, err := alice.join(id, alice.ticket(id))
	if err != nil || view.GetNation() != lobby.TutorialSeats[0] {
		t.Fatalf("alice sees %v, %v", view.GetNation(), err)
	}
	eventually(t, "the bot", func() bool { return scrape(t, a, "bots_running 1") })
	running, _ := a.matches.Match(id)
	if status, body := alice.ask(http.MethodDelete, "/"+string(id)+"/seat", ""); status != http.StatusNoContent {
		t.Fatalf("%d %s", status, body)
	}
	eventually(t, "the tutorial to stop", func() bool { _, ok := a.matches.Match(id); return !ok })
	if err := running.Err(); err != nil {
		t.Error(err)
	}
	if next := begin(); next == id {
		t.Error("the tutorial that is over came back")
	}
}
