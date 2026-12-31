package state

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func (m *Match) tryNow(seat kernel.Seat, payload []byte) (kernel.Result, error) {
	run, ok, err := m.Try(seat, payload)
	if err != nil || !ok {
		return 0, errors.Join(err, fmt.Errorf("ok is %t", ok))
	}
	return run()
}

func payloadOf(t *testing.T, c *pb.Command) []byte {
	t.Helper()
	payload, err := proto.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// wantTried tries a command, checks that nothing changed, and then gives it: the result must be the same.
func wantTried(t *testing.T, m *Match, name string, c *pb.Command, want kernel.Result) {
	t.Helper()
	before, err := m.Hash()
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.tryNow(1, payloadOf(t, c))
	if err != nil || got != want {
		t.Errorf("%s: a try gives %v, %v, want %v", name, got, err, want)
	}
	if after, err := m.Hash(); err != nil || after != before {
		t.Errorf("%s: the try has changed the match", name)
	}
	if got := send(t, m, 1, c); got != want {
		t.Errorf("%s: the command gives %v, want %v", name, got, want)
	}
}

// Every kind of command that may be tried gives the same result as the command itself, whether it is possible or not. And for a
// target that is hidden from the player the result is the one for a target that does not exist.
func TestTryTellsNothingHidden(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	england, _ := m.State().Nation(1)
	home := "york"
	var foreign string
	for p := range m.State().World.Provinces() {
		if p.Owner != england {
			foreign = p.Key
			break
		}
	}
	if send(t, m, 2, postCommand(sells, "wool", 7, 500, "venice")) != kernel.Accepted { // England does not see it.
		t.Fatal("France cannot post an offer")
	}
	hidden := marketOf(t, m, 2).GetOwnOffers()[0].GetId()
	const yes, no, unable, malformed = kernel.Accepted, kernel.InvalidTarget, kernel.NotAble, kernel.Malformed
	start, _ := m.View(1)
	technology := start.GetTechnology().GetUnknown()[0].GetTechnology()

	cases := []struct {
		name    string
		command *pb.Command
		want    kernel.Result
	}{
		{"build", queueCommand(home, "grain_farm", ""), yes},
		{"build abroad", queueCommand(foreign, "grain_farm", ""), no},
		{"build nowhere", queueCommand("atlantis", "grain_farm", ""), no},
		{"build nothing", queueCommand(home, "no_such_building", ""), malformed},
		{"train", trainCommand(home, 2, 1), yes},
		{"train abroad", trainCommand(foreign, 2, 1), no},
		{"train nowhere", trainCommand("atlantis", 2, 1), no},
		{"train too many", trainCommand(home, math.MaxUint32, 0), malformed},
		{"survey abroad", prospectCommand(foreign), no},
		{"survey nowhere", prospectCommand("atlantis"), no},
		{"survey", prospectCommand(home), yes},
		{"survey twice", prospectCommand(home), no},
		{"stop a survey abroad", cancelProspectCommand(foreign), no},
		{"stop a survey nowhere", cancelProspectCommand("atlantis"), no},
		{"stop the survey", cancelProspectCommand(home), yes},
		{"stop no survey", cancelProspectCommand(home), no},
		{"sell", postCommand(sells, "wool", 5, 500), yes},
		{"sell too much", postCommand(sells, "wool", 100_000, 500), unable},
		{"buy too much", postCommand(pb.OfferSide_OFFER_SIDE_BUY, "wool", 100_000, 10_000_000), unable},
		{"sell sand", postCommand(sells, "sand", 1, 500), malformed},
		{"sell to nobody", postCommand(sells, "wool", 1, 500, "atlantis"), no},
		{"sell to a nation that does not play", postCommand(sells, "wool", 1, 500, "japan"), no},
		{"cancel a hidden offer", cancelOfferCommand(hidden), no},
		{"cancel no offer", cancelOfferCommand(987654321), no},
		{"research", queueResearchCommand(technology), yes},
		{"research twice", queueResearchCommand(technology), unable},
		{"research nothing", queueResearchCommand("no_such_technology"), malformed},
		{"move research", moveResearchCommand(technology, 0), yes},
		{"stop research", cancelResearchCommand(technology), yes},
		{"stop no research", cancelResearchCommand(technology), no},
		{"move no research", moveResearchCommand(technology, 0), no},
	}
	for _, c := range cases {
		wantTried(t, m, c.name, c.command, c.want)
	}
	view, _ := m.View(1)
	var entry uint32
	for _, p := range view.GetEconomy().GetProvinces() {
		if p.GetProvince() == home && len(p.GetQueue()) > 0 {
			entry = p.GetQueue()[0].GetId()
		}
	}
	offer := view.GetMarket().GetOwnOffers()[0].GetId()
	wantTried(t, m, "move work", moveCommand(home, entry, 3), yes)
	wantTried(t, m, "move work abroad", moveCommand(foreign, entry, 3), no)
	wantTried(t, m, "cancel work abroad", cancelCommand(foreign, entry), no)
	wantTried(t, m, "cancel work", cancelCommand(home, entry), yes)
	wantTried(t, m, "cancel the offer", cancelOfferCommand(offer), yes)
	wantTried(t, m, "cancel the offer again", cancelOfferCommand(offer), no)
}

func TestTryRefusesOtherCommands(t *testing.T) {
	t.Parallel()
	m := newDuel(t)
	if _, err := m.tryNow(1, payloadOf(t, embargoCommand("france", true))); !errors.Is(err, ErrNotTried) {
		t.Errorf("an embargo: %v", err)
	}
	for name, payload := range map[string][]byte{"empty": {}, "no message": {0xff}, "too long": make([]byte, kernel.MaxPayload+1)} {
		if got, err := m.tryNow(1, payload); err != nil || got != kernel.Malformed {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	if _, ok, err := m.Try(9, payloadOf(t, trainCommand("york", 1, 1))); ok || err != nil {
		t.Errorf("a seat without a nation: %t, %v", ok, err)
	}
}

// tried returns what the agent of the player gets for orders that it only tries: one of every kind that the view allows, and
// for what the player does not see.
func tried(view *pb.ViewSnapshot) (asked []question) {
	add := func(tool string, with map[string]any) {
		with["dry_run"] = true
		asked = append(asked, question{tool, with})
	}
	home := "atlantis"
	if own := view.GetEconomy().GetProvinces(); len(own) > 0 {
		home = own[0].GetProvince()
		for _, p := range own {
			if c := p.GetQueue(); len(c) > 0 {
				add("queue_construction", map[string]any{"action": "move", "province": p.GetProvince(), "construction": c[0].GetId(), "position": 9})
				add("queue_construction", map[string]any{"action": "cancel", "province": p.GetProvince(), "construction": c[0].GetId()})
				break
			}
		}
	}
	for _, province := range []string{home, "venetia", "north_china_plain", "atlantis"} {
		add("queue_construction", map[string]any{"action": "build", "province": province, "building": "grain_farm"})
		add("queue_construction", map[string]any{"action": "build", "province": province, "building": "mine", "good": "iron_ore"})
		add("queue_construction", map[string]any{"action": "survey", "province": province})
		add("queue_construction", map[string]any{"action": "cancel_survey", "province": province})
		add("set_production", map[string]any{"province": province, "artisans": 1, "masters": 1})
	}
	for _, partner := range []string{"venice", "ming_china", "atlantis"} {
		add("post_trade_offer", map[string]any{"action": "post", "side": "sell", "good": "grain", "quantity": 1000, "price": 1000, "partners": []string{partner}})
	}
	add("post_trade_offer", map[string]any{"action": "post", "side": "buy", "good": "grain", "quantity": 1000, "price": 1000})
	offers := []uint64{1, 2, 3} // As good as any to guess.
	for _, o := range view.GetMarket().GetOwnOffers() {
		offers = append(offers, o.GetId())
	}
	for _, o := range view.GetMarket().GetOffers() {
		offers = append(offers, o.GetId())
	}
	for _, id := range offers[:min(len(offers), 6)] {
		add("post_trade_offer", map[string]any{"action": "cancel", "offer": strconv.FormatUint(id, 10)})
	}
	technologies := []string{"no_such_technology"}
	for _, u := range view.GetTechnology().GetUnknown()[:min(len(view.GetTechnology().GetUnknown()), 2)] {
		technologies = append(technologies, u.GetTechnology())
	}
	asked = append(asked, triedInWar(view, home)...)
	for _, t := range technologies {
		for _, action := range []string{"queue", "move", "cancel"} {
			add("set_research", map[string]any{"action": action, "technology": t})
		}
	}
	return asked
}

// triedInWar is tried for the tools for war, diplomacy and standing orders. Each question costs a copy of the match, so there is
// one for each thing that the answer could depend on, and not one for each way to ask.
func triedInWar(view *pb.ViewSnapshot, home string) (asked []question) {
	add := func(tool string, with map[string]any) {
		with["dry_run"] = true
		asked = append(asked, question{tool, with})
	}
	id := func(n uint64) string { return strconv.FormatUint(n, 10) }
	own, foreign := "12345", "12345"
	for _, u := range view.GetUnits() {
		if u.GetOwner() == view.GetNation() {
			own = id(u.GetId())
		} else {
			foreign = id(u.GetId())
		}
	}
	units := []string{own}
	// All over the map, so that a way or a goal can be one that only one of the two matches has.
	for _, hex := range [][2]int{{10, 40}, {190, 60}, {300, 75}} {
		add("order_units", map[string]any{"action": "move", "units": units, "column": hex[0], "row": hex[1]})
	}
	add("order_units", map[string]any{"action": "patrol", "units": units, "waypoints": []map[string]any{{"column": 200, "row": 50}}})
	add("order_units", map[string]any{"action": "attack", "units": units, "target": foreign})
	add("order_units", map[string]any{"action": "attack", "units": units, "target": "12345"})
	add("order_units", map[string]any{"action": "guard", "units": units, "ward": foreign})
	add("order_units", map[string]any{"action": "disembark", "units": units, "column": 190, "row": 60})
	add("disband_unit", map[string]any{"unit": own})
	for _, province := range []string{home, "venetia"} {
		add("recruit_units", map[string]any{"action": "recruit", "province": province, "unit": "pikemen"})
	}
	for _, r := range view.GetEconomy().GetProvinces() {
		if queue := r.GetRecruitment(); len(queue) > 0 {
			add("recruit_units", map[string]any{"action": "cancel", "province": r.GetProvince(), "recruitment": queue[0].GetId()})
			break
		}
	}
	for _, nation := range []string{"venice", "ming_china", "atlantis"} {
		for _, term := range []map[string]any{
			{"embassy": map[string]any{"hours": 24}},
			{"peace": map[string]any{}},
			{"payment": map[string]any{"payer": "other", "money": 1_000_000_000_000}},
			{"vassalage": map[string]any{"vassal": "sender", "tribute_percent": 10}},
			{"annexation": map[string]any{"vassal": "sender"}},
		} {
			add("propose_treaty", map[string]any{"action": "propose", "nation": nation, "terms": []any{term}})
		}
		add("respond_treaty", map[string]any{"action": "accept", "nation": nation, "number": 1})
		add("declare_war", map[string]any{"nation": nation})
		add("peace_conference", map[string]any{"action": "open", "nation": nation})
	}
	for _, t := range view.GetTreaties().GetTreaties() {
		if !t.GetSigned() {
			add("respond_treaty", map[string]any{"action": "accept", "nation": t.GetNation(), "number": t.GetNumber()})
			add("respond_treaty", map[string]any{"action": "close", "nation": t.GetNation(), "number": t.GetNumber()})
			break
		}
	}
	add("answer_call", map[string]any{"caller": "venice", "enemy": "ming_china", "join": true})
	revision := uint32(1)
	for _, c := range view.GetPeaceTalks().GetConferences() {
		revision = max(revision, c.GetRevision())
	}
	add("peace_conference", map[string]any{"action": "accept", "revision": revision})
	add("set_standing_orders", map[string]any{"action": "put", "on": true, "kind": map[string]any{
		"stance": map[string]any{"scope": map[string]any{"province": "north_china_plain"}, "stance": "hold"},
	}})
	add("set_standing_orders", map[string]any{"action": "remove", "rule": 1})
	return asked
}
