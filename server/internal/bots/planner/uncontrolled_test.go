package planner

import (
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// Uncontrolled gives each of these orders, or leaves it out, unlike the planner that a bot plays with.
func TestWhatExpandsWithoutControl(t *testing.T) {
	overloaded := func() *pb.ViewSnapshot {
		v := calm()
		v.Economy.Provinces[0].Laborers += 2 * unit
		v.Economy.Provinces[0].Labour += 2 * unit
		v.Economy.Governance.Load = 140
		return v
	}
	neighbours := func(owners ...string) *pb.ViewSnapshot {
		v := courtOf(owners...)
		v.Embassies = []*pb.Embassy{{Nation: "japan", Provinces: 9, Soldiers: 7}}
		add(v, "kongo", "pikemen", 9, 0, 0)
		return v
	}
	for name, c := range map[string]struct {
		view  *pb.ViewSnapshot
		order string
		only  bool // Only without control, or only with it.
	}{
		"farms beyond the capacity": {overloaded(), "build b grain_farm grain", true},
		"seats":                     {overloaded(), "build b governor_seat", false},
		"a war against a nation almost as strong": {neighbours("kongo", "japan*"), "declare war on japan", true},
		"a war against a minor nation": {func() *pb.ViewSnapshot {
			v := neighbours("kongo", "kilwa*")
			v.Relations = append(v.Relations, &pb.Relation{Nation: "kilwa"})
			return v
		}(), "declare war on kilwa", true},
		"a second war": {func() *pb.ViewSnapshot {
			v := neighbours("kongo", "japan*")
			atWar(v, "songhai")
			return v
		}(), "declare war on japan", true},
		"minor nations that it cannot govern": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "kongo", "kongo", "brunei")
			setMoney(v, 9000)
			v.Economy.Governance.Capacity = 80
			for _, p := range v.Economy.Provinces {
				p.FreeSlots = 0
			}
			minorOf(v, 0, 0, pb.SuitorRank_SUITOR_RANK_EQUAL)
			return v
		}(), "pay brunei 200", true},
		"peace in a war that it does not lose": {func() *pb.ViewSnapshot {
			v := courtOf("kongo", "kongo", "kongo", "japan")
			embassyWith(v, "japan", 9, 60, 100, 50)
			atWar(v, "japan")
			v.Tick = stalemate * ticksPerMinute
			return v
		}(), "propose to japan: Peace", false},
	} {
		said := func(start bots.New) (list []string) {
			for _, c := range start(bots.Game{Content: set(t), Nation: "kongo", Level: "medium"}).Decide(t.Context(), bots.Turn{View: c.view}) {
				list = append(list, say(c), sayWar(c), sayTalk(c))
			}
			return list
		}
		if with, without := said(Neutral), said(Uncontrolled); slices.Contains(with, c.order) == c.only || slices.Contains(without, c.order) != c.only {
			t.Errorf("%s: with control %q, without %q", name, with, without)
		}
	}
	at := neighbours("kongo", "japan*") // It does not declare the war that it is in.
	atWar(at, "japan")
	if list := armyOrders(Uncontrolled(bots.Game{Content: set(t), Nation: "kongo", Level: "medium"}).(*Planner), at); slices.Contains(list, "declare war on japan") {
		t.Errorf("at war it says %q", list)
	}
}
