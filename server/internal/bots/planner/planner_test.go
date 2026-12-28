package planner

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

var gameData = sync.OnceValues(func() (*content.Set, error) { return content.Load(os.DirFS("../../../../content")) })

func set(t testing.TB) *content.Set {
	t.Helper()
	s, err := gameData()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const (
	full   = pb.BuildingLimit_BUILDING_LIMIT_NONE
	noWork = pb.BuildingLimit_BUILDING_LIMIT_UNSPECIFIED
	short  = pb.WaitReason_WAIT_REASON_RESOURCES
)

func farm() *pb.Building {
	return &pb.Building{Building: "grain_farm", Good: "grain", Share: 1000, Limit: full, Made: stocks("grain", 5)}
}

func camp() *pb.Building {
	return &pb.Building{Building: "logging_camp", Good: "timber", Share: 1000, Limit: full, Made: stocks("timber", 4)}
}

func shop(key, makes string, units int64) *pb.Building {
	return &pb.Building{Building: key, Share: 1000, Limit: full, Made: stocks(makes, units)}
}

func plain(key string) *pb.Building { return &pb.Building{Building: key, Limit: noWork} }

func stocks(good string, units int64) []*pb.Stock {
	return []*pb.Stock{{Good: good, Amount: units * unit}}
}

// where is what can be built in every province of the tests.
func where() []*pb.BuildingChoice {
	list := []*pb.BuildingChoice{
		{Building: "grain_farm", Goods: []string{"grain"}},
		{Building: "pasture", Goods: []string{"livestock"}},
		{Building: "logging_camp", Goods: []string{"timber"}},
		{Building: "unknown"},
	}
	for _, key := range []string{"sawmill", "paper_mill", "road", "governor_seat", "tool_workshop", "furniture_workshop"} {
		list = append(list, &pb.BuildingChoice{Building: key})
	}
	return list
}

func land(key string, people int64, buildings ...*pb.Building) *pb.ProvinceEconomy {
	return &pb.ProvinceEconomy{
		Province: key, Laborers: people * unit, Labour: people * unit, Slots: 8, FreeSlots: uint32(8 - len(buildings)), //nolint:gosec // Few.
		Buildings: buildings, CanBuild: where(), Connection: pb.Connection_CONNECTION_LAND,
		Hunger: pb.HungerStage_HUNGER_STAGE_FED, Survey: &pb.Survey{Finished: true},
	}
}

// calm is a nation that has everything for now: food for more people than there are, room to govern them, wood,
// lumber and paper in the making, and nothing left to learn. It gives no orders.
func calm() *pb.ViewSnapshot {
	provinces := []*pb.ProvinceEconomy{
		land("a", 11, farm(), farm(), camp(), camp(), shop("sawmill", "lumber", 1), shop("paper_mill", "paper", 1)),
		land("b", 4, farm(), plain("road")),
		land("c", 3, farm(), plain("road")),
		land("d", 2, farm(), plain("road")),
	}
	provinces[0].Connection = pb.Connection_CONNECTION_CAPITAL
	return &pb.ViewSnapshot{
		Tick: 100 * ticksPerMinute, Nation: "kongo",
		Economy: &pb.Economy{
			Finances: &pb.Finances{Money: 900 * unit, Income: 300 * unit, CreditLimit: 7000 * unit, Stage: pb.SolvencyStage_SOLVENCY_STAGE_SOLVENT},
			Stock:    slices.Concat(stocks("grain", 9000), stocks("lumber", 40), stocks("paper", 50), stocks("timber", 80)),
			Flows: []*pb.Flow{
				{Reason: pb.FlowReason_FLOW_REASON_TAXATION, Gained: 4000},
				{Reason: pb.FlowReason_FLOW_REASON_UPKEEP, Lost: 700},
				{Good: "grain", Reason: pb.FlowReason_FLOW_REASON_CONSUMPTION, Lost: 20 * unit},
			},
			Provinces:  provinces,
			Transport:  &pb.Transport{Land: 80 * unit, LandUsed: 20 * unit},
			Governance: &pb.Governance{Load: 70, Capacity: 100, TaxEfficiencyPercent: 100, ArmyUpkeepPercent: 100},
		},
		Technology: &pb.Technology{Needed: 200},
		Market:     &pb.Market{},
	}
}

// say writes a command in a few words.
func say(c *pb.Command) string {
	switch o := c.GetIntention().(type) {
	case *pb.Command_QueueBuilding:
		return strings.TrimSpace(fmt.Sprintf("build %s %s %s", o.QueueBuilding.GetProvince(), o.QueueBuilding.GetBuilding(), o.QueueBuilding.GetGood()))
	case *pb.Command_CancelConstruction:
		return fmt.Sprintf("cancel %s %d", o.CancelConstruction.GetProvince(), o.CancelConstruction.GetConstruction())
	case *pb.Command_MoveConstruction:
		return fmt.Sprintf("move %s %d to %d", o.MoveConstruction.GetProvince(), o.MoveConstruction.GetConstruction(), o.MoveConstruction.GetPosition())
	case *pb.Command_TrainWorkers:
		return fmt.Sprintf("train %s %d", o.TrainWorkers.GetProvince(), o.TrainWorkers.GetArtisans())
	case *pb.Command_ProspectProvince:
		return "survey " + o.ProspectProvince.GetProvince()
	case *pb.Command_CancelProspecting:
		return "stop survey " + o.CancelProspecting.GetProvince()
	case *pb.Command_QueueResearch:
		return "research " + o.QueueResearch.GetTechnology()
	case *pb.Command_CancelResearch:
		return "stop research " + o.CancelResearch.GetTechnology()
	case *pb.Command_PostOffer:
		side := "sell"
		if o.PostOffer.GetSide() == pb.OfferSide_OFFER_SIDE_BUY {
			side = "buy"
		}
		return fmt.Sprintf("%s %d %s at %d", side, o.PostOffer.GetQuantity()/unit, o.PostOffer.GetGood(), o.PostOffer.GetPrice())
	case *pb.Command_CancelOffer:
		return fmt.Sprintf("withdraw %d", o.CancelOffer.GetOffer())
	}
	return "?"
}

func brainOf(t testing.TB) *Planner {
	t.Helper()
	return Neutral(bots.Game{Content: set(t), Nation: "kongo", Level: "medium"}).(*Planner)
}

func decide(t testing.TB, view *pb.ViewSnapshot) []string {
	t.Helper()
	list := []string{}
	for _, c := range brainOf(t).Decide(t.Context(), bots.Turn{View: view}) {
		list = append(list, say(c))
	}
	return list
}

func stock(v *pb.ViewSnapshot, good string, units int64) {
	for _, s := range v.Economy.Stock {
		if s.Good == good {
			s.Amount = units * unit
			return
		}
	}
	v.Economy.Stock = append(v.Economy.Stock, stocks(good, units)...)
}

func allow(v *pb.ViewSnapshot, province int, building string, goods ...string) {
	p := v.Economy.Provinces[province]
	p.CanBuild = append(p.CanBuild, &pb.BuildingChoice{Building: building, Goods: goods})
}

func forbid(v *pb.ViewSnapshot, building string) {
	for _, p := range v.Economy.Provinces {
		p.CanBuild = slices.DeleteFunc(p.CanBuild, func(c *pb.BuildingChoice) bool { return c.Building == building })
	}
}

func queue(v *pb.ViewSnapshot, province int, entries ...*pb.Construction) {
	p := v.Economy.Provinces[province]
	p.Queue = append(p.Queue, entries...)
	p.FreeSlots -= uint32(len(entries)) //nolint:gosec // Few.
}

func setMoney(v *pb.ViewSnapshot, units int64) { v.Economy.Finances.Money = units * unit }

func TestDecisions(t *testing.T) {
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"all is well":             {func(*pb.ViewSnapshot) {}, nil},
		"before the first minute": {func(v *pb.ViewSnapshot) { v.Economy.Flows = nil }, nil},
		"bankrupt":                {func(v *pb.ViewSnapshot) { v.Economy.Finances.Stage = pb.SolvencyStage_SOLVENCY_STAGE_BANKRUPT }, nil},
		"without land":            {func(v *pb.ViewSnapshot) { v.Economy.Provinces = nil }, nil},

		// Food.
		"too little food": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings = v.Economy.Provinces[1].Buildings[1:]
			v.Economy.Provinces[2].Buildings = v.Economy.Provinces[2].Buildings[1:]
		}, []string{"build b grain_farm grain", "build c grain_farm grain"}},
		"too little food and money below the reserve": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings = v.Economy.Provinces[1].Buildings[1:]
			v.Economy.Provinces[2].Buildings = v.Economy.Provinces[2].Buildings[1:]
			setMoney(v, 85)
		}, []string{"build b grain_farm grain"}},
		"too little food and no money": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings = v.Economy.Provinces[1].Buildings[1:]
			v.Economy.Provinces[2].Buildings = v.Economy.Provinces[2].Buildings[1:]
			setMoney(v, 70)
		}, nil},
		"soldiers eat too": {func(v *pb.ViewSnapshot) {
			v.Economy.Flows = append(v.Economy.Flows, &pb.Flow{Good: "grain", Reason: pb.FlowReason_FLOW_REASON_MILITARY_STOCK, Lost: 6 * unit})
		}, []string{"build b grain_farm grain", "build c grain_farm grain"}},
		"hungry, with a farm behind other work": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Hunger = pb.HungerStage_HUNGER_STAGE_HUNGRY
			queue(v, 1, &pb.Construction{Id: 4, Building: "road", Paid: true}, &pb.Construction{Id: 5, Building: "pasture", Good: "livestock"})
		}, []string{"move b 5 to 0"}},
		"every province is busy": {func(v *pb.ViewSnapshot) {
			for i := range v.Economy.Provinces {
				queue(v, i, &pb.Construction{Id: 1, Building: "road", Paid: true})
			}
			v.Economy.Provinces[1].Buildings = v.Economy.Provinces[1].Buildings[1:]
			v.Economy.Provinces[3].Buildings = v.Economy.Provinces[3].Buildings[1:]
		}, []string{"build b grain_farm grain"}},
		"farms are ordered already": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings[0] = &pb.Building{Building: "grain_farm", Good: "grain", Limit: pb.BuildingLimit_BUILDING_LIMIT_NEW}
			v.Economy.Provinces[2].Buildings = v.Economy.Provinces[2].Buildings[1:]
			queue(v, 2, &pb.Construction{Id: 1, Building: "grain_farm", Good: "grain", Paid: true})
		}, nil},
		"more people need more farms": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Laborers += 2 * unit
			v.Economy.Provinces[0].Labour += 2 * unit
			v.Economy.Governance.Load, v.Economy.Governance.Capacity = 72, 115
		}, []string{"build b grain_farm grain"}},

		// Solvency.
		"in debt": {func(v *pb.ViewSnapshot) {
			setMoney(v, 0)
			v.Economy.Finances.Debt, v.Economy.Finances.Stage = 50*unit, pb.SolvencyStage_SOLVENCY_STAGE_IN_DEBT
			queue(v, 1, &pb.Construction{Id: 1, Building: "road", Paid: true}, &pb.Construction{Id: 2, Building: "road", Wait: pb.WaitReason_WAIT_REASON_TURN})
			v.Economy.Provinces[2].Survey = &pb.Survey{Needed: 30}
			v.Economy.Provinces[3].Survey = &pb.Survey{Needed: 30, Done: 4}
			v.Economy.Provinces[3].ArtisanTraining = &pb.Training{Workers: 2}
			v.Technology.Queue = []*pb.Research{{Technology: "porcelain"}}
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
			v.Market.OwnOffers = []*pb.OwnOffer{
				{Id: 7, Good: "lumber", Side: pb.OfferSide_OFFER_SIDE_BUY, Price: 1000, Quantity: unit},
			}
			stock(v, "grain", 100)
		}, []string{"cancel b 2", "stop survey c", "train d 0", "stop research porcelain", "withdraw 7", "stop research porcelain", "withdraw 7"}},
		"insolvent": {func(v *pb.ViewSnapshot) {
			setMoney(v, 0)
			v.Economy.Finances.Debt, v.Economy.Finances.Stage = 9000*unit, pb.SolvencyStage_SOLVENCY_STAGE_INSOLVENT
			queue(v, 1, &pb.Construction{Id: 1, Building: "road", Paid: true, Wait: pb.WaitReason_WAIT_REASON_INSOLVENT})
			queue(v, 2, &pb.Construction{Id: 1, Building: "grain_farm", Good: "grain", Paid: true})
			v.Economy.Provinces[3].Survey = &pb.Survey{Needed: 30, Done: 4}
		}, []string{"cancel b 1", "stop survey d"}},
		"losing money with little left": {func(v *pb.ViewSnapshot) {
			setMoney(v, 120)
			v.Economy.Flows[1].Lost = 6000
			v.Economy.Governance.Load = 100
		}, nil},

		// Materials.
		"no timber": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm()}
			stock(v, "lumber", 400)
			stock(v, "paper", 400)
		}, []string{"build a logging_camp timber"}},
		"no lumber": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm(), camp()}
		}, []string{"build a sawmill", "build b logging_camp timber"}}, // The second is for the paper mill.
		"no paper and too little timber for a mill": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm(), camp(), shop("sawmill", "lumber", 1)}
		}, []string{"build a logging_camp timber"}},
		"a mill without wood": {func(v *pb.ViewSnapshot) {
			mill := &pb.Building{Building: "sawmill", Limit: pb.BuildingLimit_BUILDING_LIMIT_INPUT, Lacking: "timber"}
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm(), mill}
			stock(v, "paper", 400)
			stock(v, "timber", 400)
		}, []string{"build a logging_camp timber"}},
		"no place for a mill": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm(), camp()}
			forbid(v, "sawmill")
			forbid(v, "paper_mill")
		}, nil},
		"the last timber is for farms first": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm()}
			stock(v, "lumber", 0)
			stock(v, "timber", 95)
			forbid(v, "logging_camp")
			v.Economy.Governance.Capacity = 90
		}, []string{"build a grain_farm grain"}},
		"and then for a sawmill": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm()}
			stock(v, "lumber", 0)
			stock(v, "timber", 95)
			forbid(v, "logging_camp")
			v.Economy.Governance.Capacity = 72
		}, []string{"build a sawmill"}},

		// Administration.
		// The best farm feeds 8 people, there is room for 6, and more food is needed.
		"the next farm needs more than there is room for": {func(v *pb.ViewSnapshot) {
			for i := range v.Economy.Provinces {
				v.Economy.Provinces[i].Buildings[0].Made = stocks("grain", 8)
			}
			v.Economy.Provinces[0].Buildings[1].Made = nil
			v.Economy.Provinces[0].Laborers += 10 * unit
			v.Economy.Governance.Load = 92
		}, []string{"build b governor_seat", "build c grain_farm grain"}},
		"the next farm needs more, but there is no slot for both": {func(v *pb.ViewSnapshot) {
			for i, p := range v.Economy.Provinces {
				p.Buildings[0].Made = stocks("grain", 8)
				p.FreeSlots = uint32(i / 2) //nolint:gosec // 0 or 1.
			}
			v.Economy.Provinces[0].Buildings[1].Made = nil
			v.Economy.Provinces[0].Laborers += 10 * unit
			v.Economy.Governance.Load = 92
		}, nil},
		"the people will outgrow the capacity": {func(v *pb.ViewSnapshot) { v.Economy.Governance.Load = 95 }, []string{"build b governor_seat"}},
		"a seat is ordered": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Load = 95
			queue(v, 1, &pb.Construction{Id: 1, Building: "governor_seat", Paid: true})
		}, nil},
		"no money for a seat yet": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Load = 95
			setMoney(v, 500)
			v.Economy.Provinces[3].Survey = nil // The survey has to wait.
		}, nil},
		"nobody can make lumber for a seat": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Load = 95
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm(), camp(), shop("paper_mill", "paper", 1)}
			stock(v, "lumber", 5)
			forbid(v, "sawmill")
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
		}, []string{"buy 15 lumber at 1950"}},

		// Connections.
		"a province without a road": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[3].Connection = pb.Connection_CONNECTION_NO_LINK
			v.Economy.Provinces[3].Buildings = []*pb.Building{farm()}
		}, []string{"build d road"}},
		"a road does not help": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[3].Connection = pb.Connection_CONNECTION_NO_LINK
			allow(v, 3, "port")
		}, []string{"build d port"}},
		"the wagons are full": {func(v *pb.ViewSnapshot) { v.Economy.Transport.LandUsed = 78 * unit }, []string{"build b road"}},
		"the ships are full": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[3].Connection = pb.Connection_CONNECTION_SEA
			v.Economy.Provinces[3].Buildings[1] = plain("port")
			v.Economy.Transport.Sea, v.Economy.Transport.SeaUsed = 50*unit, 48*unit
			allow(v, 3, "port")
		}, []string{"build d port"}},
		"an occupied province gives nothing": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[3].Survey = nil
			v.Occupations = []*pb.Occupation{{Province: "d", Nation: "japan"}, {Province: "x", Nation: "japan", Occupying: true}}
		}, []string{"build b grain_farm grain"}},

		// Growth.
		"gold before all other growth": {func(v *pb.ViewSnapshot) {
			allow(v, 1, "mine", "coal", "gold", "silver")
		}, []string{"build b mine gold"}},
		"room for more people": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Laborers += 5 * unit
			v.Economy.Provinces[0].Labour += 5 * unit
			v.Economy.Provinces[1].Buildings = append(v.Economy.Provinces[1].Buildings, &pb.Building{
				Building: "pasture", Good: "livestock", Share: 500, Limit: pb.BuildingLimit_BUILDING_LIMIT_LABOUR, Made: stocks("livestock", 2),
			})
			v.Economy.Governance.Load, v.Economy.Governance.Capacity = 75, 125
		}, []string{"build a grain_farm grain"}},
		"a province to survey": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[2].Survey, v.Economy.Provinces[3].Survey = nil, nil
			v.Economy.Provinces[3].Labour += 2 * unit
		}, []string{"survey d"}},
		"one survey at a time": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[2].Survey, v.Economy.Provinces[3].Survey = nil, &pb.Survey{Needed: 30, Done: 1}
		}, nil},
		"a luxury": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Laborers += 40 * unit
			v.Economy.Provinces[0].Labour += 40 * unit
			for range 9 {
				v.Economy.Provinces[1].Buildings = append(v.Economy.Provinces[1].Buildings, farm())
			}
			v.Economy.Governance.Capacity = 200
			allow(v, 0, "cash_crop_farm", "cotton", "tea")
			stock(v, "furniture", 1)
		}, []string{"build a cash_crop_farm tea"}},
		"enough luxuries": {func(v *pb.ViewSnapshot) {
			allow(v, 0, "cash_crop_farm", "tea")
			queue(v, 2, &pb.Construction{Id: 1, Building: "cash_crop_farm", Good: "tea", Paid: true}, &pb.Construction{Id: 2, Building: "unknown"})
			v.Economy.Provinces[1].Buildings = append(v.Economy.Provinces[1].Buildings, shop("furniture_workshop", "furniture", 1), plain("unknown"))
		}, nil},
		"too few hands": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings = append(v.Economy.Provinces[1].Buildings,
				&pb.Building{Building: "cash_crop_farm", Good: "tea", Share: 1000, Limit: full, Made: stocks("tea", 2)},
				&pb.Building{Building: "mine", Good: "coal", Share: 300, Limit: pb.BuildingLimit_BUILDING_LIMIT_LABOUR, Made: stocks("coal", 1)})
			stock(v, "tea", 500)
		}, []string{"train b 2"}},
		"hands are in training": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings = append(v.Economy.Provinces[1].Buildings,
				&pb.Building{Building: "cash_crop_farm", Good: "tea", Share: 1000, Limit: full, Made: stocks("tea", 2)},
				&pb.Building{Building: "mine", Good: "coal", Share: 300, Limit: pb.BuildingLimit_BUILDING_LIMIT_LABOUR, Made: stocks("coal", 1)})
			v.Economy.Provinces[1].ArtisanTraining = &pb.Training{Workers: 1}
			stock(v, "tea", 500)
		}, nil},
		"what cannot be paid does not hold up a queue": {func(v *pb.ViewSnapshot) {
			queue(v, 1, &pb.Construction{Id: 3, Building: "fort", Wait: short, Missing: stocks("tools", 10)})
		}, []string{"cancel b 3"}},
	} {
		t.Run(name, func(t *testing.T) {
			v := calm()
			c.change(v)
			if got := decide(t, v); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func unknown(key string, money, paper int64) *pb.UnknownTechnology {
	return &pb.UnknownTechnology{Technology: key, Money: money * unit, Paper: paper * unit}
}

func TestResearch(t *testing.T) {
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"what earns most": {func(v *pb.ViewSnapshot) {
			v.Technology.Unknown = []*pb.UnknownTechnology{
				unknown("double_entry_banking", 300, 20), unknown("highland_plough_farming", 300, 20), unknown("volley_fire", 1, 1),
			}
		}, []string{"research highland_plough_farming"}},
		"nothing that earns": {func(v *pb.ViewSnapshot) {
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("gunpowder", 1, 1), unknown("double_entry_banking", 90000, 1)}
		}, nil},
		"a year that has not come": {func(v *pb.ViewSnapshot) {
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("four_course_rotation", 1, 1), unknown("selective_breeding", 1, 1)}
		}, nil},
		"what comes first": {func(v *pb.ViewSnapshot) {
			v.Tick = 9000 * ticksPerMinute
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("scientific_society", 30, 5), unknown("printing_press", 20, 5)}
		}, []string{"research printing_press"}},
		"what comes first is too early": {func(v *pb.ViewSnapshot) {
			v.Tick = 5000 * ticksPerMinute
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("spinning_jenny", 1, 1), unknown("flying_shuttle", 1, 1)}
		}, nil},
		"a prerequisite that has not come": {func(v *pb.ViewSnapshot) {
			v.Tick = 8900 * ticksPerMinute
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("river_grain_trade", 1, 1), unknown("boat_building", 1, 1)}
		}, []string{"research boat_building"}},
		"wagons are short": {func(v *pb.ViewSnapshot) {
			v.Economy.Transport.LandUsed = 72 * unit
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("niger_river_fleet", 300, 10)}
		}, []string{"research niger_river_fleet"}},
		"wagons are not": {func(v *pb.ViewSnapshot) {
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("niger_river_fleet", 300, 10)}
		}, nil},
		"capacity and other goods": {func(v *pb.ViewSnapshot) {
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("imperial_post", 300, 10), unknown("metal_movable_type", 300, 10)}
		}, []string{"research imperial_post"}},
		"too much food to govern": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Capacity = 81
			for _, p := range v.Economy.Provinces {
				p.FreeSlots = 0
			}
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("deep_water_rice", 100, 5)}
		}, nil},
		"too little paper": {func(v *pb.ViewSnapshot) {
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("highland_plough_farming", 300, 40)}
		}, nil},
		"paper that no seat needs": {func(v *pb.ViewSnapshot) {
			v.Economy.Governance.Capacity = 200
			v.Economy.Provinces[0].Buildings = v.Economy.Provinces[0].Buildings[:5]
			forbid(v, "paper_mill")
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("highland_plough_farming", 300, 40)}
		}, []string{"research highland_plough_farming"}},
		"one at a time": {func(v *pb.ViewSnapshot) {
			v.Technology.Queue = []*pb.Research{{Technology: "porcelain"}}
			v.Technology.Unknown = []*pb.UnknownTechnology{unknown("highland_plough_farming", 300, 5)}
		}, nil},
		"it eats up the reserve": {func(v *pb.ViewSnapshot) {
			setMoney(v, 40)
			v.Technology.Queue = []*pb.Research{{Technology: "porcelain"}}
		}, []string{"stop research porcelain"}},
	} {
		t.Run(name, func(t *testing.T) {
			v := calm()
			c.change(v)
			if got := decide(t, v); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestTrade(t *testing.T) {
	sell, buy := pb.OfferSide_OFFER_SIDE_SELL, pb.OfferSide_OFFER_SIDE_BUY
	hungry := func(v *pb.ViewSnapshot) {
		for _, p := range v.Economy.Provinces {
			p.Hunger, p.FreeSlots = pb.HungerStage_HUNGER_STAGE_HUNGRY, 0
		}
		stock(v, "grain", 0)
	}
	for name, c := range map[string]struct {
		change func(v *pb.ViewSnapshot)
		want   []string
	}{
		"nothing to spare": {func(*pb.ViewSnapshot) {}, nil},
		"nobody to trade with": {func(v *pb.ViewSnapshot) {
			v.Market.Partners = nil
			stock(v, "furs", 500)
		}, nil},
		"what is left over": {func(v *pb.ViewSnapshot) {
			stock(v, "furs", 500)
			stock(v, "timber", 155) // Too little to bother.
			stock(v, "grain", 20*480+100)
		}, []string{"sell 440 furs at 500", "sell 100 grain at 200"}},
		"at the price of the market": {func(v *pb.ViewSnapshot) {
			stock(v, "furs", 500)
			v.Market.Prices = []*pb.MarketPrice{{Good: "furs", Price: 600, Quantity: 10 * unit}, {Good: "furs", Price: 900, Quantity: 20 * unit}}
		}, []string{"sell 440 furs at 800"}},
		"at no price without sense": {func(v *pb.ViewSnapshot) {
			stock(v, "furs", 500)
			v.Market.Prices = []*pb.MarketPrice{{Good: "furs", Price: 90000, Quantity: 10 * unit}}
		}, []string{"sell 440 furs at 1500"}},
		"an offer that is open": {func(v *pb.ViewSnapshot) {
			stock(v, "furs", 500)
			v.Market.OwnOffers = []*pb.OwnOffer{{Id: 3, Side: sell, Good: "furs", Quantity: 100 * unit, Price: 450}}
		}, nil},
		"an old offer at a wrong price": {func(v *pb.ViewSnapshot) {
			v.Tick = 1000 * ticksPerMinute
			v.Market.OwnOffers = []*pb.OwnOffer{{Id: 3, Side: sell, Good: "furs", Quantity: 100 * unit, Price: 4500}}
		}, []string{"withdraw 3"}},
		"an offer to buy that is not needed": {func(v *pb.ViewSnapshot) {
			v.Market.OwnOffers = []*pb.OwnOffer{{Id: 3, Side: buy, Good: "furs", Quantity: 100 * unit, Price: 4500}}
		}, []string{"withdraw 3"}},
		"hunger": {hungry, []string{"buy 1500 grain at 600"}},
		"food runs out soon": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings, v.Economy.Provinces[2].Buildings = nil, nil
			for _, p := range v.Economy.Provinces {
				p.FreeSlots = 0
			}
			stock(v, "grain", 1000)
		}, []string{"buy 1500 grain at 600"}},
		"food lasts for a while": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[1].Buildings, v.Economy.Provinces[2].Buildings = nil, nil
			for _, p := range v.Economy.Provinces {
				p.FreeSlots = 0
			}
		}, nil},
		"hunger with food on its way": {func(v *pb.ViewSnapshot) {
			hungry(v)
			v.Market.Cargo = []*pb.Cargo{{Good: "grain", Amount: 4740 * unit}}
		}, []string{"buy 60 grain at 600"}},
		"hunger and food for sale": {func(v *pb.ViewSnapshot) {
			hungry(v)
			v.Market.OwnOffers = []*pb.OwnOffer{
				{Id: 3, Side: sell, Good: "grain", Quantity: 100 * unit, Price: 200}, {Id: 4, Side: buy, Good: "fish", Quantity: unit, Price: 200},
			}
		}, []string{"withdraw 4", "withdraw 3"}},
		"hunger and an offer to buy": {func(v *pb.ViewSnapshot) {
			hungry(v)
			v.Market.OwnOffers = []*pb.OwnOffer{{Id: 4, Side: buy, Good: "grain", Quantity: unit, Price: 200}}
		}, nil},
		"hunger and debt": {func(v *pb.ViewSnapshot) {
			hungry(v)
			setMoney(v, 0)
			v.Economy.Finances.Debt = unit
			stock(v, "grain", 20000) // Nobody sells food while people are hungry.
		}, nil},
		"hunger without money": {func(v *pb.ViewSnapshot) {
			hungry(v)
			setMoney(v, 0)
		}, nil},
		"no wood of its own": {func(v *pb.ViewSnapshot) {
			v.Economy.Provinces[0].Buildings = []*pb.Building{farm(), farm(), shop("sawmill", "lumber", 1)}
			stock(v, "timber", 5)
			stock(v, "lumber", 5)
			forbid(v, "logging_camp")
			forbid(v, "paper_mill")
		}, []string{"buy 95 timber at 325"}},
		"as many offers as there may be": {func(v *pb.ViewSnapshot) {
			stock(v, "furs", 500)
			for i := range 20 {
				v.Market.OwnOffers = append(v.Market.OwnOffers, &pb.OwnOffer{Id: uint64(i), Side: sell, Good: "wool", Price: 250}) //nolint:gosec // Few.
			}
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			v := calm()
			v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
			c.change(v)
			if got := decide(t, v); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestAPoorReserveStopsTrade(t *testing.T) {
	v := calm()
	v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
	v.Economy.Flows[1].Lost = 6000 // It loses money and has little.
	setMoney(v, 120)
	n := brainOf(t).rules.summarise(v)
	m := newMemory(0)
	p := newPlan(n, &m)
	p.staySolvent()
	p.wanted[lumber] = 5 * unit
	if p.offer(lumber, 0, false) || len(p.commands) != 0 {
		t.Errorf("it buys lumber: %v", p.commands)
	}
}

// The brain decides once a minute, however often it is asked.
func TestOnceAMinute(t *testing.T) {
	brain := brainOf(t)
	v := calm()
	v.Economy.Governance.Load = 95
	count := func(tick uint32, results ...bots.Result) int {
		v.Tick = tick
		return len(brain.Decide(t.Context(), bots.Turn{View: v, Results: results}))
	}
	if first, again, next := count(30000), count(30299), count(30300); first != 1 || again != 0 || next != 1 {
		t.Errorf("it gave %d, %d and %d orders", first, again, next)
	}
}

func TestRefusedOrdersWait(t *testing.T) {
	brain := brainOf(t)
	v := calm()
	v.Economy.Governance.Load = 95
	result := func(c *pb.Command, code pb.CommandResultCode) []bots.Result {
		return []bots.Result{{Command: c, Result: &pb.CommandResult{Code: code}}}
	}
	at := func(minute uint32, results []bots.Result) []*pb.Command {
		v.Tick = minute * ticksPerMinute
		return brain.Decide(t.Context(), bots.Turn{View: v, Results: results})
	}
	order := at(100, nil)[0]
	if got := say(order); got != "build b governor_seat" {
		t.Fatal(got)
	}
	if got := say(at(101, result(order, pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED))[0]); got != "build b governor_seat" {
		t.Errorf("after a limit of the rate: %s", got)
	}
	second := at(102, result(order, pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE))[0]
	if got := say(second); got != "build c governor_seat" {
		t.Errorf("after a refusal: %s", got)
	}
	if got := say(at(111, nil)[0]); got != "build c governor_seat" {
		t.Errorf("before the pause is over: %s", got)
	}
	if got := say(at(112, nil)[0]); got != "build b governor_seat" {
		t.Errorf("after the pause: %s", got)
	}
	at(113, result(order, pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET))
	if got := say(at(132, nil)[0]); got != "build c governor_seat" {
		t.Errorf("the second pause is not longer: %s", got)
	}
	at(133, result(order, pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED))
	if got := say(at(134, nil)[0]); got != "build b governor_seat" {
		t.Errorf("after it was accepted: %s", got)
	}
}

func TestPausesEnd(t *testing.T) {
	m := newMemory(0)
	for range 20 {
		m.pause(buyKey, 0)
	}
	if m.allows(buyKey, longestPause-1) || !m.allows(buyKey, longestPause) {
		t.Errorf("the pause is %+v", m.refused[buyKey])
	}
}

// A nation in default on a loan may not buy anything, so one refusal counts for all goods.
func TestOrderKeys(t *testing.T) {
	offer := func(side pb.OfferSide, good string) *pb.Command {
		return &pb.Command{Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{Side: side, Good: good}}}
	}
	keys := map[string]bool{}
	for _, c := range []*pb.Command{
		offer(pb.OfferSide_OFFER_SIDE_BUY, "fish"), offer(pb.OfferSide_OFFER_SIDE_BUY, "timber"),
		offer(pb.OfferSide_OFFER_SIDE_SELL, "fish"), offer(pb.OfferSide_OFFER_SIDE_SELL, "timber"),
		{Intention: &pb.Command_QueueBuilding{QueueBuilding: &pb.QueueBuilding{Province: "a", Building: "road"}}},
		{Intention: &pb.Command_QueueResearch{QueueResearch: &pb.QueueResearch{Technology: "a"}}},
		{Intention: &pb.Command_ProspectProvince{ProspectProvince: &pb.ProspectProvince{Province: "a"}}},
		{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: "a"}}},
		{Intention: &pb.Command_RecruitSpy{RecruitSpy: &pb.RecruitSpy{}}},
		{Intention: &pb.Command_SendSpy{SendSpy: &pb.SendSpy{Nation: "a", Technology: "a"}}},
		{Intention: &pb.Command_SendSpy{SendSpy: &pb.SendSpy{Nation: "b", Technology: "a"}}},
		{Intention: &pb.Command_CancelOffer{CancelOffer: &pb.CancelOffer{}}},
		{},
	} {
		keys[orderKey(c)] = true
	}
	if len(keys) != 11 {
		t.Errorf("the keys are %v", keys)
	}
}

func TestATimeoutLeavesTheRest(t *testing.T) {
	v := calm()
	v.Economy.Governance.Load = 95
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if got := brainOf(t).Decide(ctx, bots.Turn{View: v}); len(got) != 0 {
		t.Errorf("Decide() = %v", got)
	}
}

func TestOrdersOfADecisionAreLimited(t *testing.T) {
	v := calm()
	for i := range 60 {
		p := land(fmt.Sprintf("p%02d", i), 4, farm())
		p.Queue = []*pb.Construction{{Id: 1, Building: "fort", Wait: short}}
		v.Economy.Provinces = append(v.Economy.Provinces, p)
	}
	if got := decide(t, v); len(got) != mostOrders {
		t.Errorf("%d orders", len(got))
	}
}

func TestTheSameViewGivesTheSameOrders(t *testing.T) {
	v := calm()
	v.Economy.Provinces[1].Survey = nil
	v.Economy.Governance.Load = 95
	setMoney(v, 5000)
	stock(v, "furs", 700)
	stock(v, "wool", 700)
	v.Market.Partners = []*pb.TradePartner{{Nation: "japan"}}
	v.Technology.Unknown = []*pb.UnknownTechnology{unknown("double_entry_banking", 300, 20), unknown("merino_wool", 300, 20)}
	first := decide(t, v)
	for range 20 {
		if again := decide(t, v); !slices.Equal(first, again) {
			t.Fatalf("%q and %q", first, again)
		}
	}
	if len(first) < 4 {
		t.Errorf("only %q", first)
	}
}

func TestWhatGoodsAreWorth(t *testing.T) {
	r := newRules(set(t), levelOf(t, "medium"))
	for _, good := range r.goods {
		if r.worth[good] <= 0 || r.worth[good] > 50*unit {
			t.Errorf("%s is worth %d", good, r.worth[good])
		}
	}
	if r.worth[timber] != 250 || r.worth[lumber] != 1500 || r.worth["gold"] != 20*unit || r.worth["tools"] <= r.worth["bronze"] {
		t.Errorf("worth = %v", r.worth)
	}
	if (&rules{}).withRole(content.RoleFort) != nil || r.withRole(content.RoleFort).key != "fort" {
		t.Error("withRole() is wrong")
	}
}

// A game without roads, ports and seats has nothing to build for them.
func TestOtherGameData(t *testing.T) {
	v := calm()
	v.Economy.Governance.Load = 95
	v.Economy.Transport.LandUsed = 80 * unit
	v.Economy.Provinces[3].Connection = pb.Connection_CONNECTION_BLOCKADED
	brain := brainOf(t)
	brain.rules.buildings = slices.DeleteFunc(brain.rules.buildings, func(b *building) bool { return b.role != "" })
	if got := brain.Decide(t.Context(), bots.Turn{View: v}); len(got) != 0 {
		t.Errorf("Decide() = %v", got)
	}
}

func BenchmarkDecide(b *testing.B) {
	v := calm()
	for i := range 40 {
		v.Economy.Provinces = append(v.Economy.Provinces, land(fmt.Sprintf("p%02d", i), 20, farm(), farm(), plain("road")))
	}
	v.Technology.Unknown = nil
	for key := range set(b).Techs.All() {
		v.Technology.Unknown = append(v.Technology.Unknown, unknown(key, 300, 20))
	}
	brain := brainOf(b)
	for b.Loop() {
		v.Tick += ticksPerMinute
		brain.Decide(b.Context(), bots.Turn{View: v})
	}
}

func TestNobodyEats(t *testing.T) {
	v := calm()
	v.Economy.Provinces[0].Laborers = 0
	v.Economy.Provinces = v.Economy.Provinces[:1]
	if got := brainOf(t).rules.summarise(v).foodLasts(); got != foodKept {
		t.Errorf("foodLasts() = %d", got)
	}
}
