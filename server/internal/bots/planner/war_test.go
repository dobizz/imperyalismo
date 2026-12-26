package planner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// The land of these tests is a strip of plains, 11 rows high. Each province is 5 hexes wide and has its town in the
// middle, so towns are 5 minutes apart for pikemen. Kongo is the nation that plays, and its capital is the first one.
const (
	landRow, landColumn = 50, 100
	townRow             = landRow + 5
)

func townOf(province int) (column, row uint32) {
	return uint32(landColumn + 5*province + 2), townRow //nolint:gosec // Small.
}

// realm returns a view of kongo with a province for each owner. A * after the owner marks a town that is in sight, and
// owner/occupier one that is occupied.
func realm(owners ...string) *pb.ViewSnapshot {
	v := calm()
	v.Economy.Provinces = nil
	v.SupplyReach = &pb.SupplyReach{}
	skip := uint32(landRow * 360)
	for row := uint32(landRow); row <= landRow+10; row++ {
		v.SupplyReach.Land = append(v.SupplyReach.Land, skip+landColumn, uint32(5*len(owners))) //nolint:gosec // Small.
		skip = 360 - landColumn - uint32(5*len(owners))                                         //nolint:gosec // Small.
		for i, text := range owners {
			text, visible := strings.CutSuffix(text, "*")
			owner, occupier, _ := strings.Cut(text, "/")
			run := func(column, count int, occupier string) {
				r := &pb.HexRun{Column: uint32(column), Row: row, Province: fmt.Sprintf("p%d", i), Owner: owner, Occupier: occupier, Visible: visible || owner == "kongo"} //nolint:gosec // Small.
				if !r.Visible {
					r.LastSeenTick = v.Tick - 5*ticksPerMinute
				}
				for range count {
					r.Terrain = append(r.Terrain, pb.Terrain_TERRAIN_PLAINS)
				}
				v.Hexes = append(v.Hexes, r)
			}
			start := landColumn + 5*i
			if row != townRow {
				run(start, 5, "")
				continue
			}
			run(start, 2, "")
			run(start+2, 1, occupier)
			run(start+3, 2, "")
			v.Towns = append(v.Towns, &pb.Town{Column: uint32(start + 2), Row: row}) //nolint:gosec // Small.
			if owner == "kongo" {
				p := land(fmt.Sprintf("p%d", i), 8, farm(), farm())
				if i == 0 {
					p.Connection = pb.Connection_CONNECTION_CAPITAL
				}
				v.Economy.Provinces = append(v.Economy.Provinces, p)
			}
		}
	}
	v.Economy.UnitTerms = []*pb.UnitTerms{
		{Unit: "archers", Cost: append(stocks("", 50), stocks("lumber", 2)...), Minutes: 15, People: unit, Strength: 8000},
		{Unit: "arquebusiers", Cost: stocks("", 100), Minutes: 20, People: unit, Strength: 12000},
		{Unit: "bombards", Cost: stocks("", 10), Minutes: 20, People: unit, Strength: 20000, Locked: true},
		{Unit: "galleys", Cost: stocks("", 10), Minutes: 20, People: unit, Strength: 90000},
	}
	return v
}

// atWar adds a war of kongo with others.
func atWar(v *pb.ViewSnapshot, others ...string) {
	if v.Warfare == nil {
		v.Warfare = &pb.Warfare{}
	}
	for i, o := range others {
		w := &pb.War{Aggressor: o, Defender: "kongo"}
		if i%2 == 1 {
			w = &pb.War{Aggressor: "kongo", Defender: o}
		}
		v.Warfare.Wars = append(v.Warfare.Wars, w)
	}
}

// add puts units at a town, or some hexes east of it. Their IDs count on.
func add(v *pb.ViewSnapshot, owner, kind string, count, province, east int) []*pb.Unit {
	column, row := townOf(province)
	column += uint32(east) //nolint:gosec // Small, and never beyond the first column.
	var list []*pb.Unit
	for range count {
		u := &pb.Unit{Id: uint64(len(v.Units) + 1), Owner: owner, Type: kind, Column: column, Row: row, Strength: 4}
		if owner == "kongo" {
			morale := uint32(1000)
			u.Strength, u.FullStrength, u.Morale, u.Stance = 10000, 10000, &morale, pb.Stance_STANCE_DEFENSIVE
		}
		v.Units = append(v.Units, u)
		list = append(list, u)
	}
	return list
}

func siegeOf(province, besieger string, progress, needed, pace uint32) *pb.Siege {
	return &pb.Siege{Province: province, Besieger: besieger, Progress: progress, Needed: needed, Pace: pace}
}

// sayWar writes what is said to units, with the town and the hexes east of it for a place.
func sayWar(c *pb.Command) string {
	switch o := c.GetIntention().(type) {
	case *pb.Command_MoveUnits:
		verb := "move"
		if o.MoveUnits.GetAttack() {
			verb = "attack"
		}
		x := int(o.MoveUnits.GetColumn()) - landColumn - 2
		return fmt.Sprintf("%s %v to p%d%+d", verb, o.MoveUnits.GetUnits(), (x+2)/5, (x+2)%5-2)
	case *pb.Command_RecruitUnit:
		return "recruit " + o.RecruitUnit.GetProvince() + " " + o.RecruitUnit.GetUnit()
	case *pb.Command_CancelRecruitment:
		return fmt.Sprintf("dismiss %s %d", o.CancelRecruitment.GetProvince(), o.CancelRecruitment.GetRecruitment())
	case *pb.Command_DisbandUnit:
		return fmt.Sprintf("disband %d", o.DisbandUnit.GetUnit())
	case *pb.Command_DeclareWar:
		return "declare war on " + o.DeclareWar.GetNation()
	}
	return ""
}

// armyOrders returns what a brain says about units, without the economy.
func armyOrders(p *Planner, v *pb.ViewSnapshot) []string {
	list := []string{}
	for _, c := range p.Decide(context.Background(), bots.Turn{View: v}) {
		if s := sayWar(c); s != "" {
			list = append(list, s)
		}
	}
	return list
}

func TestWarDecisions(t *testing.T) {
	order := func(u *pb.Unit, kind pb.OrderKind, province int) {
		column, row := townOf(province)
		u.Order = &pb.UnitOrder{Kind: kind, Hexes: []uint32{uint32(placeAt(column, row))}} //nolint:gosec // On the map.
	}
	const attackMove, move = pb.OrderKind_ORDER_KIND_ATTACK_MOVE, pb.OrderKind_ORDER_KIND_MOVE
	for name, c := range map[string]struct {
		owners []string
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"peace, with a garrison": {[]string{"kongo", "kongo"}, func(v *pb.ViewSnapshot) { add(v, "kongo", "pikemen", 1, 0, 0) }, nil},
		"peace, with an empty post at the border": {[]string{"kongo", "kongo", "kongo", "japan"}, func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 2, 0, 0)
		}, []string{"move [2] to p2+0"}},
		"a garrison is on its way": {[]string{"kongo", "kongo", "kongo", "japan"}, func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 1, 0, 0)
			order(add(v, "kongo", "pikemen", 1, 1, 0)[0], move, 2)
		}, nil},
		"no garrison against a nation with a pact": {[]string{"kongo", "kongo", "kongo", "japan"}, func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 2, 0, 0)
			v.Obligations = &pb.Obligations{Pacts: []*pb.Pact{{Nation: "japan", Kind: pb.PactKind_PACT_KIND_NON_AGGRESSION}}}
		}, nil},
		"one soldier is all that so few people can spare": {[]string{"kongo", "kongo", "kongo", "japan"}, func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 1, 0, 0)
		}, nil},
		"a lost soldier goes home": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			add(v, "kongo", "pikemen", 2, 0, 0)
			add(v, "kongo", "pikemen", 1, 1, 0)
		}, []string{"move [3] to p0+0"}},

		// Recruiting.
		"the first soldier": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(*pb.ViewSnapshot) {}, []string{"recruit p0 archers"}},
		"the lumber is for a seat": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			stock(v, "lumber", 26)
		}, nil},
		"gunpowder for better ones": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			stock(v, "gunpowder", 20)
		}, []string{"recruit p0 arquebusiers"}},
		"one is in training": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Recruitment = []*pb.Recruitment{{Id: 3, Unit: "archers", Paid: true}}
		}, nil},
		"one waits and is paid soon": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Recruitment = []*pb.Recruitment{{Id: 3, Unit: "archers"}}
		}, nil},
		"one waits in vain": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Recruitment = []*pb.Recruitment{{Id: 3, Unit: "archers", Wait: short}}
		}, []string{"dismiss p0 3", "recruit p1 archers"}},
		"hungry": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Hunger = pb.HungerStage_HUNGER_STAGE_HUNGRY
		}, nil},
		"in debt": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			setMoney(v, 0)
			v.Economy.Finances.Debt = unit
		}, nil},
		"insolvent": {[]string{"kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			setMoney(v, 0)
			v.Economy.Finances.Debt, v.Economy.Finances.Stage = 9000*unit, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT
			v.Economy.Provinces[0].Recruitment = []*pb.Recruitment{{Id: 3, Unit: "archers", Paid: true}}
			add(v, "kongo", "pikemen", 2, 0, 0)[1].Strength = 4000
		}, []string{"dismiss p0 3", "disband 2"}},
		"insolvent without an army": {[]string{"kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			v.Economy.Finances.Debt, v.Economy.Finances.Stage = 9000*unit, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT
		}, nil},
		"war far away": {[]string{"kongo", "kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			add(v, "kongo", "pikemen", 1, 0, 0)
		}, nil},
		"war near": {[]string{"kongo", "kongo", "kongo", "japan"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			add(v, "kongo", "pikemen", 1, 0, 0)
		}, []string{"recruit p0 archers", "recruit p1 archers", "recruit p2 archers"}},
		"a town is lost": {[]string{"kongo", "kongo", "kongo/japan"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 135)
			add(v, "kongo", "pikemen", 1, 0, 0)
		}, []string{"recruit p0 archers"}},
		"recruits keep away from the enemy": {[]string{"kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			add(v, "japan", "pikemen", 1, 1, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			setMoney(v, 200)
		}, []string{"recruit p0 archers", "attack [2] to p1+0"}},

		// Defence.
		"units near a threatened town come in time": {[]string{"kongo", "kongo", "kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 5, 1, 0)
			add(v, "japan", "pikemen", 3, 3, 0)
		}, []string{"attack [1 2 3 4 5] to p2+0"}},
		"an enemy that is far away": {[]string{"kongo", "kongo", "kongo", "japan*", "japan*", "japan*", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			add(v, "japan", "pikemen", 4, 6, 0)
		}, nil},
		"too strong, so the garrison leaves": {[]string{"kongo", "kongo", "kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			add(v, "kongo", "pikemen", 2, 2, 0)
			add(v, "japan", "pikemen", 9, 2, 3)
		}, []string{"move [2 3] to p1+0"}},
		"too strong, but nowhere to go": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 2, 0, 0)
			add(v, "japan", "pikemen", 9, 0, 3)
		}, nil},
		"the capital holds out a little longer": {[]string{"kongo", "kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 2, 0, 0)
			add(v, "japan", "pikemen", 3, 0, 2)
		}, nil},
		"a fort helps": {[]string{"kongo", "kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			v.Economy.Provinces[1].Buildings = append(v.Economy.Provinces[1].Buildings, plain("fort"), plain("unknown"))
			add(v, "kongo", "pikemen", 1, 1, 0)
			add(v, "japan", "pikemen", 3, 1, 3)
		}, nil},
		"they meet before they fight": {[]string{"kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 5, 0, 0)
			add(v, "japan", "pikemen", 3, 2, 0)
			add(v, "kongo", "pikemen", 1, 2, -1)
		}, []string{"move [9 1 2 3 4] to p1+0"}},
		"and go on together": {[]string{"kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 5, 1, 0)
			add(v, "japan", "pikemen", 3, 2, 1)
			add(v, "kongo", "pikemen", 1, 0, 0)
		}, []string{"attack [1 2 3 4 5] to p2+1"}},
		"they go straight on without another town": {[]string{"kongo"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 5, 0, 0)
			add(v, "japan", "pikemen", 3, 0, 2)
		}, []string{"attack [1 2 3 4 5] to p0+2"}},
		"besieged by nobody knows whom": {[]string{"kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 4, 0, 0)
			v.Sieges = []*pb.Siege{siegeOf("p1", "japan", 100, 36000, 100), siegeOf("p0", "japan", 0, 36000, 0), siegeOf("x", "japan", 0, 1, 1)}
		}, []string{"attack [1 2 3] to p1+0"}},
		"an enemy that was seen a while ago": {[]string{"kongo", "kongo", "japan"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 3, 0, 0)
			column, row := townOf(2)
			v.LastSeenUnits = []*pb.Unit{{Column: column, Row: row, Owner: "japan", Type: "pikemen"}, {Column: column, Row: row, Owner: "venice", Type: "pikemen"}}
		}, []string{"attack [1 2] to p1+0"}},
		"an enemy that was seen long ago": {[]string{"kongo", "kongo", "japan"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			for _, r := range v.Hexes {
				r.LastSeenTick = 1
			}
			add(v, "kongo", "pikemen", 1, 0, 0)
			column, row := townOf(2)
			v.LastSeenUnits = []*pb.Unit{{Column: column, Row: row, Owner: "japan", Type: "pikemen"}}
		}, nil},

		// Attack.
		"an empty town, with a guard at home": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 5, 0, 0)
		}, []string{"attack [2 3] to p1+0"}},
		"the army is on its way, and a new brain leaves it at that": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			for _, u := range add(v, "kongo", "pikemen", 5, 0, 0)[1:3] {
				order(u, attackMove, 1)
			}
		}, nil},
		"defenders are on their way": {[]string{"kongo", "kongo", "kongo"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			for _, u := range add(v, "kongo", "pikemen", 5, 0, 0) {
				order(u, move, 1)
			}
			add(v, "japan", "pikemen", 3, 2, 0)
		}, nil},
		"a garrison that nobody sees": {[]string{"kongo", "japan"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 4, 0, 0)
		}, nil},
		"enough for one that nobody sees": {[]string{"kongo", "japan"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 7, 0, 0)
		}, []string{"attack [2 3 4 5 6] to p1+0"}},
		"the own town first": {[]string{"kongo", "japan*", "kongo/japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 5, 0, 0)
		}, []string{"attack [2 3] to p2+0"}},
		"beyond supply": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			v.SupplyReach.Land = []uint32{landRow*360 + landColumn, 5}
			add(v, "kongo", "pikemen", 5, 0, 0)
		}, nil},
		"the army is there": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			add(v, "kongo", "pikemen", 3, 1, 0)
			v.Sieges = []*pb.Siege{siegeOf("p1", "kongo", 100, 36000, 100)}
		}, nil},
		"the siege has become hopeless": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			add(v, "kongo", "pikemen", 3, 1, 0)
			add(v, "japan", "pikemen", 5, 1, 2)
			v.Sieges = []*pb.Siege{siegeOf("p1", "kongo", 100, 36000, 100)}
		}, []string{"move [2 3 4] to p0+0"}},
		"an enemy on the way": {[]string{"kongo", "japan*", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			for _, u := range add(v, "kongo", "pikemen", 3, 1, 0) {
				order(u, attackMove, 2)
			}
			add(v, "japan", "pikemen", 5, 1, -2)
			v.Sieges = []*pb.Siege{siegeOf("p2", "kongo", 100, 36000, 100)}
		}, []string{"move [2 3 4] to p0+0"}},
		"a siege shows the fort": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			add(v, "kongo", "pikemen", 2, 1, 0)
			v.Sieges = []*pb.Siege{siegeOf("p1", "kongo", 100, 108000, 25)}
		}, []string{"move [2 3] to p0+0"}},
		"units short of supply go back": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			for i, u := range add(v, "kongo", "pikemen", 2, 1, 0) {
				u.Supply = []pb.SupplyStage{pb.SupplyStage_SUPPLY_STAGE_SHORT, pb.SupplyStage_SUPPLY_STAGE_STARVING}[i]
			}
		}, []string{"move [2 3] to p0+0"}},
		"units that go home already": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			add(v, "kongo", "pikemen", 1, 0, 0)
			u := add(v, "kongo", "pikemen", 1, 1, 0)[0]
			u.Supply = pb.SupplyStage_SUPPLY_STAGE_SHORT
			order(u, move, 0)
		}, nil},
		"units aboard, in flight and unknown ones": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan")
			setMoney(v, 0)
			list := add(v, "kongo", "pikemen", 3, 0, 0)
			list[0].Aboard, list[1].Routed, list[2].Type = 9, true, "merchant_ships"
		}, nil},
		"the town of an ally is a refuge, and no target": {[]string{"kongo", "japan/venice", "japan/austria"}, func(v *pb.ViewSnapshot) {
			atWar(v, "japan", "austria")
			setMoney(v, 0)
			v.Obligations = &pb.Obligations{Pacts: []*pb.Pact{{Nation: "venice", Kind: pb.PactKind_PACT_KIND_ALLIANCE}}}
			add(v, "kongo", "pikemen", 1, 0, 0)
			add(v, "kongo", "pikemen", 1, 1, 0)
		}, nil},

		// War of its own choice.
		"a cause and a weak neighbour": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
			add(v, "japan", "pikemen", 1, 1, 0)
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, []string{"declare war on japan"}},
		"a cause against a minor nation": {[]string{"kongo", "kilwa*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"kilwa"}}
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, nil},
		"no cause": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{}
			v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, nil},
		"a cause, but a pact": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
			v.Obligations = &pb.Obligations{Pacts: []*pb.Pact{{Nation: "japan", UntilTick: v.Tick + 100}}}
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, nil},
		"a cause, but a truce": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}, Truces: []*pb.Truce{{Nation: "japan", UntilTick: v.Tick + 100}}}
			v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, nil},
		"a cause, but notice of another war": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
			v.Obligations = &pb.Obligations{Notices: []*pb.WarNotice{{Nation: "venice"}}}
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, nil},
		"a cause, but little money": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
			add(v, "kongo", "pikemen", 9, 0, 0)
			setMoney(v, 200)
		}, nil},
		"a cause, but the whole army of the other is too strong": {[]string{"kongo", "japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, nil},
		"somebody else holds its town": {[]string{"kongo", "venice/japan*"}, func(v *pb.ViewSnapshot) {
			v.Warfare = &pb.Warfare{Causes: []string{"japan"}}
			v.Embassies = []*pb.Embassy{{Nation: "japan", Soldiers: 2}}
			add(v, "kongo", "pikemen", 9, 0, 0)
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			v := realm(c.owners...)
			c.change(v)
			if got := armyOrders(brainOf(t), v); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// All of the land counts, and what is on it.
func TestOneSiegeAfterAnother(t *testing.T) {
	v := realm("kongo", "japan*", "japan*")
	atWar(v, "japan")
	setMoney(v, 0)
	add(v, "kongo", "pikemen", 5, 0, 0)
	p := brainOf(t)
	step := func(want ...string) {
		t.Helper()
		v.Tick += 25
		if got := armyOrders(p, v); !slices.Equal(got, want) {
			t.Fatalf("tick %d: got %q, want %q", v.Tick, got, want)
		}
	}
	step("attack [2 3] to p1+0")
	step() // The order is on its way, although the view does not show it.
	step()
	if v.Tick += sameAgain; !slices.Equal(armyOrders(p, v), []string{"attack [2 3] to p1+0"}) {
		t.Error("an order that came to nothing is not given again")
	}

	column, row := townOf(1)
	for _, u := range v.Units[1:3] {
		u.Column, u.Row = column, row
	}
	v.Sieges = []*pb.Siege{siegeOf("p1", "kongo", 100, 36000, 0)}
	step()
	v.Tick += stalledTicks / 2
	step()
	v.Tick += stalledTicks
	step("attack [2 3] to p2+0") // It stands still for too long, so the army looks for another town.
	if c := p.memory.campaigns; len(c) != 1 || c[0].province != "p2" {
		t.Errorf("the campaigns are %v", c)
	}

	// Peace.
	v.Warfare = nil
	v.Tick += ticksPerMinute
	armyOrders(p, v)
	if v.Tick += 5; len(armyOrders(p, v)) > 0 {
		t.Error("at peace it gave orders twice in a minute")
	}
}

func TestATownThatFellIsNoTarget(t *testing.T) {
	v := realm("kongo", "japan/kongo*")
	atWar(v, "japan")
	setMoney(v, 0)
	add(v, "kongo", "pikemen", 4, 0, 0)
	p := brainOf(t)
	p.memory.campaigns = []campaign{{"p1", 0}}
	if armyOrders(p, v); len(p.memory.campaigns) > 0 {
		t.Error("it still goes for the town")
	}
}

// The defenders stay for a while when the enemy is out of sight, and the others do not leave for an attack.
func TestAlarmLasts(t *testing.T) {
	v := realm("kongo", "kongo", "japan*")
	atWar(v, "japan")
	setMoney(v, 0)
	add(v, "kongo", "pikemen", 5, 1, 0)
	enemy := add(v, "japan", "pikemen", 1, 2, 0)
	p := brainOf(t)
	armyOrders(p, v)
	if _, ok := p.memory.alarm["p1"]; !ok {
		t.Fatal("no alarm")
	}
	enemy[0].Owner = "venice"
	if v.Tick += 25; len(armyOrders(p, v)) > 0 {
		t.Error("they left at once")
	}
	if v.Tick += alarmTicks; len(armyOrders(p, v)) == 0 {
		t.Error("they never leave")
	}
}

// Without a town to go for, one unit looks for it at the edge of the known land.
func TestScouts(t *testing.T) {
	v := realm("kongo", "japan")
	atWar(v, "japan")
	setMoney(v, 0)
	v.Towns = v.Towns[:1]
	add(v, "kongo", "pikemen", 3, 0, 0)
	add(v, "kongo", "light_horse", 1, 0, 0)
	p := brainOf(t)
	got := p.Decide(t.Context(), bots.Turn{View: v})
	if len(got) != 1 || !slices.Equal(got[0].GetMoveUnits().GetUnits(), []uint64{4}) || got[0].GetMoveUnits().GetColumn() < landColumn+5 {
		t.Fatalf("got %v", got)
	}
	to := placeAt(got[0].GetMoveUnits().GetColumn(), got[0].GetMoveUnits().GetRow())
	v.Units[3].Order = &pb.UnitOrder{Kind: pb.OrderKind_ORDER_KIND_MOVE, Hexes: []uint32{uint32(to)}} //nolint:gosec // On the map.
	if v.Tick += 25; len(armyOrders(p, v)) > 0 {
		t.Error("the scout got another order on its way")
	}
	v.Units[3].Order = nil // It could not get there.
	v.Tick += 2 * sameAgain
	p.memory.sent[4] = sent{to: to, tick: int64(v.Tick) - sameAgain - 1}
	got = p.Decide(t.Context(), bots.Turn{View: v})
	for _, c := range got {
		if m := c.GetMoveUnits(); m != nil && placeAt(m.GetColumn(), m.GetRow()) == to {
			t.Error("it tries the same place again")
		}
	}
	v.SupplyReach = nil
	v.Tick += 2 * sameAgain
	if got := armyOrders(brainOf(t), v); len(got) > 0 {
		t.Errorf("without supply: %q", got)
	}
}

func TestWarships(t *testing.T) {
	lands := []string{"kongo", "kongo"}
	coast := func(ships, foes int) (*pb.ViewSnapshot, *Planner) {
		v := realm(lands...)
		atWar(v, "japan")
		setMoney(v, 0)
		for _, r := range v.Hexes { // Water in the south, two hexes from the towns, and to the edge of the land.
			if r.Row >= townRow+2 {
				r.Province, r.Owner = "sea", ""
				for i := range r.Terrain {
					r.Terrain[i] = pb.Terrain_TERRAIN_COAST
				}
			}
		}
		for _, p := range v.Economy.Provinces {
			p.Harbour = true
		}
		for _, u := range append(add(v, "kongo", "galleys", ships, 0, 0), add(v, "japan", "galleys", foes, 0, 2)...) {
			u.Row += 4
		}
		return v, brainOf(t)
	}
	v, p := coast(3, 1)
	if got := p.Decide(t.Context(), bots.Turn{View: v}); len(got) != 1 || !got[0].GetMoveUnits().GetAttack() || len(got[0].GetMoveUnits().GetUnits()) != 3 {
		t.Errorf("against a weaker one: %v", got)
	}
	v, p = coast(1, 3)
	for _, u := range v.Units[1:] {
		u.Row++
	}
	if got := p.Decide(t.Context(), bots.Turn{View: v}); len(got) > 0 {
		t.Errorf("there is no harbour without the enemy, but %v", got)
	}
	v, p = coast(1, 0)
	v.Units[0].Column += 7
	if got := p.Decide(t.Context(), bots.Turn{View: v}); len(got) != 1 || got[0].GetMoveUnits().GetAttack() {
		t.Errorf("a ship without a task: %v", got)
	}
	v, p = coast(1, 0)
	for _, r := range v.Hexes {
		for i := range r.Terrain {
			r.Terrain[i] = pb.Terrain_TERRAIN_PLAINS
		}
	}
	if got := p.Decide(t.Context(), bots.Turn{View: v}); len(got) > 0 {
		t.Errorf("without a sea: %v", got)
	}

	// With nothing to do at home they blockade the enemy, unless it is stronger there.
	lands = []string{"kongo", "venice", "japan"}
	blockade := func(v *pb.ViewSnapshot, p *Planner) bool {
		for _, c := range p.Decide(t.Context(), bots.Turn{View: v}) {
			if m := c.GetMoveUnits(); m.GetAttack() {
				return placeAt(m.GetColumn(), m.GetRow()).distance(placeAt(v.Towns[2].Column, v.Towns[2].Row)) <= 2
			}
		}
		return false
	}
	if v, p = coast(2, 0); !blockade(v, p) {
		t.Error("nobody blockades the enemy")
	}
	v, p = coast(2, 0)
	for _, u := range v.Units {
		u.Morale = proto.Uint32(1)
	}
	if blockade(v, p) {
		t.Error("tired ships blockade")
	}
	v, p = coast(2, 0)
	for _, u := range add(v, "japan", "galleys", 5, 2, 3) {
		u.Row += 4
	}
	if blockade(v, p) {
		t.Error("they blockade a stronger enemy")
	}
}

func TestRefusedOrdersToUnits(t *testing.T) {
	v := realm("kongo", "japan*")
	atWar(v, "japan")
	setMoney(v, 0)
	add(v, "kongo", "pikemen", 5, 0, 0)
	for code, again := range map[pb.CommandResultCode]int{
		pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET: 1, // One of them fell. The others go.
		pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE:       0,
		pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED:   1,
	} {
		p := brainOf(t)
		first := p.Decide(t.Context(), bots.Turn{View: v})
		if len(first) != 1 {
			t.Fatalf("got %v", first)
		}
		result := []bots.Result{{Command: first[0], Result: &pb.CommandResult{Code: code}}}
		if got := p.Decide(t.Context(), bots.Turn{View: v, Results: result}); len(got) != again {
			t.Errorf("%v: then %d orders", code, len(got))
		}
	}
	for _, c := range []*pb.Command{
		{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: "japan"}}},
		{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: "p0"}}},
		{Intention: &pb.Command_CancelRecruitment{CancelRecruitment: &pb.CancelRecruitment{Province: "p0"}}},
		{Intention: &pb.Command_DisbandUnit{DisbandUnit: &pb.DisbandUnit{Unit: 1}}},
	} {
		m := newMemory(0)
		m.learn([]bots.Result{{Command: c, Result: &pb.CommandResult{Code: pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE}}}, 1)
		if m.allows(orderKey(c), 2) || !m.allows("other", 2) {
			t.Errorf("%v is not remembered by itself", c)
		}
	}
}

func TestNoTimeForUnits(t *testing.T) {
	v := realm("kongo", "japan*")
	atWar(v, "japan")
	add(v, "kongo", "pikemen", 5, 0, 0)
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errors.New("too late"))
	if got := brainOf(t).Decide(ctx, bots.Turn{View: v}); len(got) > 0 {
		t.Errorf("got %v", got)
	}
}

// There is only so much room in one answer.
func TestTooManyOrders(t *testing.T) {
	r := brainOf(t).rules
	m := newMemory(0)
	f := newFront(r, &m, realm("kongo"), 1)
	f.survey()
	u := func(id uint64) force { return force{{id: id, at: 0, kind: r.guess}} }
	f.send(u(1), 5000, true)
	f.send(u(2), 5000, true)
	if len(f.commands) != 1 || len(m.sent) != 1 {
		t.Errorf("%d commands, %v", len(f.commands), m.sent)
	}
	m.sent[1] = sent{to: 9000, tick: f.tick - 1}
	if f.needsOrder(u(1)[0], 5000, true) {
		t.Error("two orders in a second")
	}
	m.forget(f.tick + 2*alarmTicks)
	if len(m.sent) > 0 {
		t.Error("old orders are kept")
	}
}

func TestOdds(t *testing.T) {
	r := brainOf(t).rules
	some := func(kind string, count int) (list force) {
		for range count {
			list = append(list, &troop{kind: r.kinds[kind], power: r.kinds[kind].strength})
		}
		return list
	}
	even := ground{cover: 100}
	for name, c := range map[string]struct {
		a, b force
		g    ground
		want int64
	}{
		"even":                     {some("pikemen", 2), some("pikemen", 2), even, 100},
		"twice as many":            {some("pikemen", 4), some("pikemen", 2), even, 200},
		"nobody attacks":           {nil, some("pikemen", 2), even, 0},
		"nobody defends":           {some("pikemen", 1), nil, even, certain},
		"hills":                    {some("pikemen", 4), some("pikemen", 2), ground{cover: 75}, 150},
		"a fort":                   {some("pikemen", 4), some("pikemen", 2), ground{cover: 100, extra: 20000}, 100},
		"archers against pikemen":  {some("archers", 5), some("pikemen", 4), even, 150},
		"pikemen against cavalry":  {some("pikemen", 3), some("lancers", 2), even, 200},
		"a mixed army":             {some("pikemen", 2), append(some("pikemen", 1), some("lancers", 1)...), even, 122},
		"land units against ships": {some("pikemen", 2), some("galleys", 1), even, 0},
	} {
		if got := r.odds(c.a, c.b, c.g); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// The planner counts distances and ways as the rules do.
func TestGeographyIsThatOfTheWorld(t *testing.T) {
	hex := func(p place) world.Hex {
		h, err := world.HexAt(p.column(), p.row())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	places := []place{0, 359, placeAt(0, 149), placeAt(359, 149), placeAt(100, 50), placeAt(101, 51), placeAt(358, 51), placeAt(2, 60)}
	for _, a := range places {
		var next []place
		for _, h := range hex(a).Neighbours() {
			next = append(next, placeAt(uint32(h.Col()), uint32(h.Row()))) //nolint:gosec // On the map.
		}
		if got := a.around(); !slices.Equal(got, next) {
			t.Errorf("around %v: %v, want %v", a, got, next)
		}
		for _, b := range places {
			if got, want := a.distance(b), hex(a).Distance(hex(b)); got != want {
				t.Errorf("from %v to %v: %d, want %d", a, b, got, want)
			}
		}
	}

	v := realm("kongo", "kongo", "kongo", "kongo")
	for i, r := range v.Hexes { // A wall of water with a gap, and rough land.
		for j := range r.Terrain {
			switch {
			case i%7 == 3:
				r.Terrain[j] = pb.Terrain_TERRAIN_HILLS
			case i%11 == 5 && j > 1:
				r.Terrain[j] = pb.Terrain_TERRAIN_OCEAN
			}
		}
	}
	rules, a := brainOf(t).rules, &atlas{}
	a.update(v.Hexes)
	var costs world.Costs
	for terrain, cost := range rules.enter {
		costs[terrain] = uint16(cost) //nolint:gosec // Small.
	}
	known := func(h world.Hex) (world.Terrain, bool) {
		terrain := a.at(placeAt(uint32(h.Col()), uint32(h.Row()))) //nolint:gosec // On the map.
		return world.Terrain(terrain), rules.enter[terrain] > 0    //nolint:gosec // The numbers are the same.
	}
	goal := placeAt(townOf(0))
	ways := a.to(goal, rules)
	var finder world.Pathfinder
	checked := 0
	for from := placeAt(landColumn, landRow); from < placeAt(landColumn+20, landRow+10); from++ {
		if rules.enter[a.at(from)] == 0 {
			continue
		}
		way, err := finder.Find(hex(from), hex(goal), known, &costs)
		cost, ok := ways[from]
		if ok != (err == nil) || ok && cost != int64(way.Cost) {
			t.Fatalf("from %d: %d %v, want %d %v", from, cost, ok, way.Cost, err)
		}
		checked++
	}
	if checked < 100 {
		t.Errorf("only %d ways", checked)
	}
	if len(a.to(placeAt(5, 5), rules)) != 1 {
		t.Error("there is a way to unknown land")
	}
	if runAt(v.Hexes, 0) != nil || runAt(v.Hexes, placeAt(landColumn+30, landRow)) != nil {
		t.Error("a stretch of unknown land")
	}
}
