package mcptest

import (
	"math"
	"slices"
	"strconv"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// Board is what a case knows of a match: what the player sees, and what a rival sees whom the player has not met.
type Board struct{ Own, Rival *pb.ViewSnapshot }

// Case is one order, as an agent gives it with a tool and as a browser gives it with a command. An agent and a browser that go
// through all cases in two matches that are the same must get the same results in the same ticks.
type Case struct {
	Name, Tool string
	// Order returns the arguments of the tool besides those that all have, and the command without its ID.
	Order func(Board) (arguments map[string]any, command *pb.Command)
	Want  pb.CommandResultCode
	// Before is how many times the same order has to be accepted first, to get to a limit. It may be nil.
	Before func(Board) int
	// Meanwhile is what the rival does first, a second before. It may be nil.
	Meanwhile func(Board) *pb.Command
	// NoDryRun says that the tool cannot try the order.
	NoDryRun bool
	// NoTick says that an agent gets the refusal without the match, and so without a tick: the order accepts what is not there, and
	// if it came in the same moment, it could take land that nobody has asked the player about.
	NoTick bool
}

const (
	accepted  = pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED
	malformed = pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED
	noTarget  = pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET
	notAble   = pb.CommandResultCode_COMMAND_RESULT_CODE_NOT_ABLE
)

type arguments = map[string]any

// home is the province of the player that most cases are about.
func (b Board) home() string { return b.Own.GetEconomy().GetProvinces()[0].GetProvince() }

// foreign is a province that the player does not own and has never seen.
func (b Board) foreign() string { return b.Rival.GetEconomy().GetProvinces()[0].GetProvince() }

// queued is an entry of the queue of a province that has one, or of none.
func queued(v *pb.ViewSnapshot) (province string, entry uint32) {
	for _, p := range v.GetEconomy().GetProvinces() {
		for _, c := range p.GetQueue() {
			return p.GetProvince(), c.GetId()
		}
	}
	return "", 0
}

func ownOffer(v *pb.ViewSnapshot) uint64 {
	for _, o := range v.GetMarket().GetOwnOffers() {
		return o.GetId()
	}
	return 0
}

func (b Board) technology() string { return b.Own.GetTechnology().GetUnknown()[0].GetTechnology() }

// The mirrors: each returns what the two sides send for one and the same order.

func build(province, building, good string) (arguments, *pb.Command) {
	a := arguments{"action": "build", "province": province, "building": building}
	if good != "" {
		a["good"] = good
	}
	return a, &pb.Command{Intention: &pb.Command_QueueBuilding{QueueBuilding: &pb.QueueBuilding{Province: province, Building: building, Good: good}}}
}

func moveWork(province string, entry, position uint32) (arguments, *pb.Command) {
	return arguments{"action": "move", "province": province, "construction": entry, "position": position},
		&pb.Command{Intention: &pb.Command_MoveConstruction{MoveConstruction: &pb.MoveConstruction{Province: province, Construction: entry, Position: position}}}
}

func cancelWork(province string, entry uint32) (arguments, *pb.Command) {
	return arguments{"action": "cancel", "province": province, "construction": entry},
		&pb.Command{Intention: &pb.Command_CancelConstruction{CancelConstruction: &pb.CancelConstruction{Province: province, Construction: entry}}}
}

func survey(province string) (arguments, *pb.Command) {
	return arguments{"action": "survey", "province": province},
		&pb.Command{Intention: &pb.Command_ProspectProvince{ProspectProvince: &pb.ProspectProvince{Province: province}}}
}

func cancelSurvey(province string) (arguments, *pb.Command) {
	return arguments{"action": "cancel_survey", "province": province},
		&pb.Command{Intention: &pb.Command_CancelProspecting{CancelProspecting: &pb.CancelProspecting{Province: province}}}
}

func train(province string, artisans, masters uint32) (arguments, *pb.Command) {
	return arguments{"province": province, "artisans": artisans, "masters": masters},
		&pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: province, Artisans: artisans, Masters: masters}}}
}

func post(side, good string, quantity, price int64, partners ...string) (arguments, *pb.Command) {
	a := arguments{"action": "post", "good": good, "quantity": quantity, "price": price}
	offer := &pb.PostOffer{Good: good, Quantity: quantity, Price: price, Partners: partners}
	switch side {
	case "buy":
		offer.Side = pb.OfferSide_OFFER_SIDE_BUY
	case "sell":
		offer.Side = pb.OfferSide_OFFER_SIDE_SELL
	}
	if side != "" {
		a["side"] = side
	}
	if len(partners) > 0 {
		a["partners"] = partners
	}
	return a, &pb.Command{Intention: &pb.Command_PostOffer{PostOffer: offer}}
}

func cancelOffer(id uint64) (arguments, *pb.Command) {
	return arguments{"action": "cancel", "offer": strconv.FormatUint(id, 10)}, &pb.Command{Intention: &pb.Command_CancelOffer{CancelOffer: &pb.CancelOffer{Offer: id}}}
}

func research(technology string) (arguments, *pb.Command) {
	return arguments{"action": "queue", "technology": technology}, &pb.Command{Intention: &pb.Command_QueueResearch{QueueResearch: &pb.QueueResearch{Technology: technology}}}
}

func moveResearch(technology string, position uint32) (arguments, *pb.Command) {
	return arguments{"action": "move", "technology": technology, "position": position},
		&pb.Command{Intention: &pb.Command_MoveResearch{MoveResearch: &pb.MoveResearch{Technology: technology, Position: position}}}
}

func cancelResearch(technology string) (arguments, *pb.Command) {
	return arguments{"action": "cancel", "technology": technology}, &pb.Command{Intention: &pb.Command_CancelResearch{CancelResearch: &pb.CancelResearch{Technology: technology}}}
}

// Cases returns the orders of the tools that act: for each of them those that are possible and every way to be refused. They
// have to run in this order, each on the board of its moment. A new tool that acts, and a new action of one, needs some, or
// TestEveryOrderHasCases in internal/mcpserver fails.
//
// The rival needs an offer that the player does not see, and an entry in a construction queue. See warCases for more.
//
// What gives land away is not among them: the match takes it from the browser at once, and an agent has to wait for the player.
func Cases() []Case {
	construction := func(name string, want pb.CommandResultCode, order func(Board) (arguments, *pb.Command)) Case {
		return Case{Name: name, Tool: "queue_construction", Order: order, Want: want}
	}
	production := func(name string, want pb.CommandResultCode, order func(Board) (arguments, *pb.Command)) Case {
		return Case{Name: name, Tool: "set_production", Order: order, Want: want}
	}
	trade := func(name string, want pb.CommandResultCode, order func(Board) (arguments, *pb.Command)) Case {
		return Case{Name: name, Tool: "post_trade_offer", Order: order, Want: want}
	}
	science := func(name string, want pb.CommandResultCode, order func(Board) (arguments, *pb.Command)) Case {
		return Case{Name: name, Tool: "set_research", Order: order, Want: want}
	}
	cases := []Case{
		construction("build", accepted, func(b Board) (arguments, *pb.Command) { return build(b.home(), "sawmill", "") }),
		construction("build again", accepted, func(b Board) (arguments, *pb.Command) { return build(b.home(), "sawmill", "") }),
		construction("build in a province of another nation", noTarget, func(b Board) (arguments, *pb.Command) { return build(b.foreign(), "sawmill", "") }),
		construction("build in a province that is not there", noTarget, func(Board) (arguments, *pb.Command) { return build("atlantis", "sawmill", "") }),
		construction("build without a province", malformed, func(Board) (arguments, *pb.Command) { return build("", "sawmill", "") }),
		construction("build nothing", malformed, func(b Board) (arguments, *pb.Command) { return build(b.home(), "", "") }),
		construction("build what is not in the rules", malformed, func(b Board) (arguments, *pb.Command) { return build(b.home(), "space_port", "") }),
		construction("build a workshop that extracts", malformed, func(b Board) (arguments, *pb.Command) { return build(b.home(), "sawmill", "iron") }),
		construction("build without the technology", notAble, func(b Board) (arguments, *pb.Command) { return build(b.home(), "porcelain_kiln", "") }),
		construction("build a mine where the player knows of nothing", noTarget, func(b Board) (arguments, *pb.Command) { return build(b.home(), "mine", "silver") }),
		construction("move", accepted, func(b Board) (arguments, *pb.Command) { p, e := queued(b.Own); return moveWork(p, e, 1) }),
		construction("move past the end", accepted, func(b Board) (arguments, *pb.Command) { p, e := queued(b.Own); return moveWork(p, e, math.MaxUint32) }),
		construction("move work of another nation", noTarget, func(b Board) (arguments, *pb.Command) { p, e := queued(b.Rival); return moveWork(p, e, 0) }),
		construction("move work that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return moveWork(b.home(), 999, 0) }),
		construction("move nothing", malformed, func(b Board) (arguments, *pb.Command) { return moveWork(b.home(), 0, 0) }),
		construction("cancel work of another nation", noTarget, func(b Board) (arguments, *pb.Command) { p, e := queued(b.Rival); return cancelWork(p, e) }),
		construction("cancel work that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return cancelWork(b.home(), 999) }),
		construction("cancel nothing", malformed, func(b Board) (arguments, *pb.Command) { return cancelWork(b.home(), 0) }),
		construction("cancel", accepted, func(b Board) (arguments, *pb.Command) { p, e := queued(b.Own); return cancelWork(p, e) }),
		construction("stop a survey before there is one", noTarget, func(b Board) (arguments, *pb.Command) { return cancelSurvey(b.home()) }),
		construction("survey", accepted, func(b Board) (arguments, *pb.Command) { return survey(b.home()) }),
		construction("survey what is being surveyed", noTarget, func(b Board) (arguments, *pb.Command) { return survey(b.home()) }),
		construction("survey a province of another nation", noTarget, func(b Board) (arguments, *pb.Command) { return survey(b.foreign()) }),
		construction("survey a province that is not there", noTarget, func(Board) (arguments, *pb.Command) { return survey("atlantis") }),
		construction("survey nothing", malformed, func(Board) (arguments, *pb.Command) { return survey("") }),
		construction("stop the survey of another nation", noTarget, func(b Board) (arguments, *pb.Command) { return cancelSurvey(b.foreign()) }),
		construction("stop a survey of nothing", malformed, func(Board) (arguments, *pb.Command) { return cancelSurvey("") }),
		construction("stop the survey", accepted, func(b Board) (arguments, *pb.Command) { return cancelSurvey(b.home()) }),
		construction("build in a full province", noTarget, func(b Board) (arguments, *pb.Command) { return build(b.home(), "sawmill", "") }),

		production("train", accepted, func(b Board) (arguments, *pb.Command) { return train(b.home(), 2, 1) }),
		production("train nobody", accepted, func(b Board) (arguments, *pb.Command) { return train(b.home(), 0, 0) }),
		production("train in a province of another nation", noTarget, func(b Board) (arguments, *pb.Command) { return train(b.foreign(), 2, 1) }),
		production("train in a province that is not there", noTarget, func(Board) (arguments, *pb.Command) { return train("atlantis", 2, 1) }),
		production("train without a province", malformed, func(Board) (arguments, *pb.Command) { return train("", 2, 1) }),
		production("train too many", malformed, func(b Board) (arguments, *pb.Command) { return train(b.home(), 1001, 0) }),
		production("train far too many", malformed, func(b Board) (arguments, *pb.Command) { return train(b.home(), 0, math.MaxUint32) }),

		trade("sell", accepted, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 500) }),
		trade("sell to one nation", accepted, func(b Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 500, b.Rival.GetNation()) }),
		trade("buy", accepted, func(Board) (arguments, *pb.Command) { return post("buy", "grain", 1000, 1) }),
		trade("sell more than there is", notAble, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 100_000_000, 500) }),
		trade("buy for more than there is", notAble, func(Board) (arguments, *pb.Command) { return post("buy", "grain", 100_000_000, 10_000_000) }),
		trade("sell to a nation that is not there", noTarget, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 500, "atlantis") }),
		trade("sell to a nation that does not play", noTarget, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 500, "inca_empire") }),
		trade("sell to oneself", noTarget, func(b Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 500, b.Own.GetNation()) }),
		trade("sell to a nation without a name", malformed, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 500, "") }),
		trade("sell what is not in the rules", malformed, func(Board) (arguments, *pb.Command) { return post("sell", "sand", 1000, 500) }),
		trade("sell nothing", malformed, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 0, 500) }),
		trade("sell less than nothing", malformed, func(Board) (arguments, *pb.Command) { return post("sell", "grain", -1000, 500) }),
		trade("sell half a unit", malformed, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 500, 500) }),
		trade("sell for nothing", malformed, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 0) }),
		trade("sell for the highest price that there is", malformed, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, math.MaxInt64) }),
		trade("neither buy nor sell", malformed, func(Board) (arguments, *pb.Command) { return post("", "grain", 1000, 500) }),
		trade("cancel an offer that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return cancelOffer(ownOffer(b.Rival)) }),
		trade("cancel an offer that is not there", noTarget, func(Board) (arguments, *pb.Command) { return cancelOffer(123456789) }),
		trade("cancel no offer", malformed, func(Board) (arguments, *pb.Command) { return cancelOffer(0) }),
		trade("cancel an offer", accepted, func(b Board) (arguments, *pb.Command) { return cancelOffer(ownOffer(b.Own)) }),
		trade("one offer too many", notAble, func(Board) (arguments, *pb.Command) { return post("sell", "grain", 1000, 500) }),

		science("research", accepted, func(b Board) (arguments, *pb.Command) { return research(b.technology()) }),
		science("research what is in the queue", notAble, func(b Board) (arguments, *pb.Command) { return research(b.technology()) }),
		science("research what the nation knows", notAble, func(b Board) (arguments, *pb.Command) { return research(b.Own.GetTechnology().GetKnown()[0]) }),
		science("research what is not in the rules", malformed, func(Board) (arguments, *pb.Command) { return research("warp_drive") }),
		science("research nothing", malformed, func(Board) (arguments, *pb.Command) { return research("") }),
		science("move research", accepted, func(b Board) (arguments, *pb.Command) { return moveResearch(b.technology(), 5) }),
		science("move research that is not in the queue", noTarget, func(b Board) (arguments, *pb.Command) { return moveResearch(b.Own.GetTechnology().GetKnown()[0], 0) }),
		science("move research that is not in the rules", noTarget, func(Board) (arguments, *pb.Command) { return moveResearch("warp_drive", 0) }),
		science("move no research", malformed, func(Board) (arguments, *pb.Command) { return moveResearch("", 0) }),
		science("cancel research", accepted, func(b Board) (arguments, *pb.Command) { return cancelResearch(b.technology()) }),
		science("cancel research that is not in the queue", noTarget, func(b Board) (arguments, *pb.Command) { return cancelResearch(b.technology()) }),
		science("cancel no research", malformed, func(Board) (arguments, *pb.Command) { return cancelResearch("") }),
	}
	for i := range cases {
		switch cases[i].Name {
		case "build in a full province":
			cases[i].Before = func(b Board) int { return int(b.Own.GetEconomy().GetProvinces()[0].GetFreeSlots()) }
		case "one offer too many":
			cases[i].Before = func(b Board) int { return offersOfANation - len(b.Own.GetMarket().GetOwnOffers()) }
		}
	}
	for n := range researchQueue + 1 {
		want := accepted
		if n == researchQueue {
			want = notAble // The queue is full.
		}
		cases = append(cases, science("research number "+strconv.Itoa(n+1), want, func(b Board) (arguments, *pb.Command) {
			return research(b.Own.GetTechnology().GetUnknown()[n].GetTechnology())
		}))
	}
	return slices.Concat(recruitCases(), cases, warCases())
}

// The limits in content/balance that the cases reach. When one changes there, the results here change too.
const (
	offersOfANation = 20
	researchQueue   = 8
	rulesOfANation  = 50
)

// Ordering returns the names of the tools that Cases has orders for.
func Ordering() (names []string) {
	return []string{
		"answer_call", "declare_war", "disband_unit", "order_units", "peace_conference", "post_trade_offer", "propose_treaty", "queue_construction",
		"recruit_units", "respond_treaty", "set_production", "set_research", "set_standing_orders",
	}
}

// SmallBoard has what every case needs, for tests without a match.
func SmallBoard() Board {
	province := func(key string) *pb.Economy {
		return &pb.Economy{Provinces: []*pb.ProvinceEconomy{{Province: key, FreeSlots: 2, Queue: []*pb.Construction{{Id: 7}}}}}
	}
	unknown := make([]*pb.UnknownTechnology, researchQueue+1)
	for i := range unknown {
		unknown[i] = &pb.UnknownTechnology{Technology: "technology_" + strconv.Itoa(i)}
	}
	treaties := &pb.Treaties{}
	for i := range Proposals() {
		treaties.Treaties = append(treaties.Treaties, &pb.Treaty{Nation: "ming_china", Number: uint32(i + 1)}) //nolint:gosec // Few.
	}
	economy := province("venetia")
	economy.Provinces[0].Recruitment = []*pb.Recruitment{{Id: 3}}
	return Board{
		Own: &pb.ViewSnapshot{
			Nation: "venice", Economy: economy, Market: &pb.Market{OwnOffers: []*pb.OwnOffer{{Id: 1 << 63}}},
			Technology: &pb.Technology{Known: []string{"farming"}, Unknown: unknown},
			Units: []*pb.Unit{
				{Id: 1<<63 + 1, Owner: "venice", Type: "archers"},
				{Id: 12, Owner: "venice", Type: "archers"},
				{Id: 13, Owner: "venice", Type: ship},
				{Id: 21, Owner: "ottoman_empire", Type: "archers"},
			},
			Hexes: []*pb.HexRun{
				{Column: 190, Row: 50, Province: "venetia", Terrain: []pb.Terrain{pb.Terrain_TERRAIN_COAST, pb.Terrain_TERRAIN_PLAINS}},
				{Column: 192, Row: 50, Province: "adriatic_sea", Terrain: []pb.Terrain{pb.Terrain_TERRAIN_OCEAN}},
			},
			Treaties: treaties, StandingOrders: &pb.StandingOrders{Rules: []*pb.StandingRule{{Rule: 5}}},
		},
		Rival: &pb.ViewSnapshot{
			Nation: "ming_china", Economy: province("beijing"), Market: &pb.Market{OwnOffers: []*pb.OwnOffer{{Id: 44}}},
			Units: []*pb.Unit{{Id: 31, Owner: "ming_china", Type: "archers"}},
		},
	}
}
