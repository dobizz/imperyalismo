package mcptest

import (
	"math"
	"strconv"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// The cases for the tools of war, diplomacy and standing orders. They need a third nation, the neighbour, with a unit that the
// player sees. The rival needs a unit that the player does not see, and has made the player the proposals of Proposals.

// Proposals returns what the rival has to propose to the player before the cases run, in this order.
func Proposals() [][]*pb.TreatyTerm {
	gift := []*pb.TreatyTerm{{Term: &pb.TreatyTerm_Payment{Payment: &pb.TreatyPayment{
		Payer: pb.TreatySide_TREATY_SIDE_SENDER, Asset: &pb.TreatyPayment_Money{Money: 1000},
	}}}}
	return [][]*pb.TreatyTerm{embassy(24), gift, gift, {{Term: &pb.TreatyTerm_Alliance{Alliance: &pb.TreatyAlliance{Hours: 720}}}}}
}

func embassy(hours uint32) []*pb.TreatyTerm {
	return []*pb.TreatyTerm{{Term: &pb.TreatyTerm_Embassy{Embassy: &pb.TreatyEmbassy{Hours: hours}}}}
}

func embassyTerms(hours uint32) []any { return []any{arguments{"embassy": arguments{"hours": hours}}} }

const ship = "merchant_ships"

func units(v *pb.ViewSnapshot, is func(*pb.Unit) bool) (ids []uint64) {
	for _, u := range v.GetUnits() {
		if is(u) {
			ids = append(ids, u.GetId())
		}
	}
	return append(ids, 0, 0) // Then a case that finds none is refused, and says so.
}

func own(v *pb.ViewSnapshot, ships bool) []uint64 {
	return units(v, func(u *pb.Unit) bool { return u.GetOwner() == v.GetNation() && (u.GetType() == ship) == ships })
}

func (b Board) soldier() uint64 { return own(b.Own, false)[0] }
func (b Board) friend() uint64  { return own(b.Own, false)[1] }
func (b Board) ship() uint64    { return own(b.Own, true)[0] }

// hidden is a unit of the rival, by the ID that the rival knows. The player has never seen it.
func (b Board) hidden() uint64 { return own(b.Rival, false)[0] }

// seen is a unit of the neighbour.
func (b Board) seen() uint64 {
	return units(b.Own, func(u *pb.Unit) bool { return u.GetOwner() != b.Own.GetNation() })[0]
}

func (b Board) neighbour() string {
	for _, u := range b.Own.GetUnits() {
		if u.GetOwner() != b.Own.GetNation() {
			return u.GetOwner()
		}
	}
	return ""
}

// hex returns a hex that the player sees, of land in the province home or of sea.
func (b Board) hex(sea bool) (column, row uint32) {
	for _, run := range b.Own.GetHexes() {
		for i, terrain := range run.GetTerrain() {
			isSea := terrain == pb.Terrain_TERRAIN_OCEAN
			if isSea == sea && terrain != pb.Terrain_TERRAIN_COAST && (sea || run.GetProvince() == b.home()) {
				return run.GetColumn() + uint32(i), run.GetRow() //nolint:gosec // On the map.
			}
		}
	}
	return 0, 0
}

// proposal is the number of the oldest open proposal of the rival.
func (b Board) proposal() uint32 {
	for _, t := range b.Own.GetTreaties().GetTreaties() {
		if t.GetNation() == b.Rival.GetNation() && !t.GetSigned() && !t.GetProposed() {
			return t.GetNumber()
		}
	}
	return 0
}

func (b Board) rule() uint32 {
	for _, r := range b.Own.GetStandingOrders().GetRules() {
		return r.GetRule()
	}
	return 0
}

func texts(ids []uint64) []string {
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = strconv.FormatUint(id, 10)
	}
	return list
}

func recruit(province, unit string) (arguments, *pb.Command) {
	return arguments{"action": "recruit", "province": province, "unit": unit},
		&pb.Command{Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: province, Unit: unit}}}
}

func moveRecruit(province string, entry, position uint32) (arguments, *pb.Command) {
	return arguments{"action": "move", "province": province, "recruitment": entry, "position": position},
		&pb.Command{Intention: &pb.Command_MoveRecruitment{MoveRecruitment: &pb.MoveRecruitment{Province: province, Recruitment: entry, Position: position}}}
}

func cancelRecruit(province string, entry uint32) (arguments, *pb.Command) {
	return arguments{"action": "cancel", "province": province, "recruitment": entry},
		&pb.Command{Intention: &pb.Command_CancelRecruitment{CancelRecruitment: &pb.CancelRecruitment{Province: province, Recruitment: entry}}}
}

func disband(unit uint64) (arguments, *pb.Command) {
	return arguments{"unit": strconv.FormatUint(unit, 10)}, &pb.Command{Intention: &pb.Command_DisbandUnit{DisbandUnit: &pb.DisbandUnit{Unit: unit}}}
}

func order(action string, ids []uint64, more arguments) arguments {
	a := arguments{"action": action, "units": texts(ids)}
	for k, v := range more {
		a[k] = v
	}
	return a
}

func (b Board) march(sea bool, ids ...uint64) (arguments, *pb.Command) {
	column, row := b.hex(sea)
	return order("move", ids, arguments{"column": column, "row": row, "attack_on_way": true, "formation": "together"}),
		&pb.Command{Intention: &pb.Command_MoveUnits{MoveUnits: &pb.MoveUnits{
			Units: ids, Column: column, Row: row, Attack: true, Formation: pb.Formation_FORMATION_TOGETHER,
		}}}
}

func stop(ids ...uint64) (arguments, *pb.Command) {
	return order("stop", ids, nil), &pb.Command{Intention: &pb.Command_StopUnits{StopUnits: &pb.StopUnits{Units: ids}}}
}

func attack(target uint64, ids ...uint64) (arguments, *pb.Command) {
	return order("attack", ids, arguments{"target": strconv.FormatUint(target, 10)}),
		&pb.Command{Intention: &pb.Command_AttackUnit{AttackUnit: &pb.AttackUnit{Units: ids, Target: target}}}
}

func (b Board) patrol(points int, sea bool, ids ...uint64) (arguments, *pb.Command) {
	column, row := b.hex(sea)
	told, way := []arguments{}, []*pb.Waypoint(nil)
	for range points {
		told = append(told, arguments{"column": column, "row": row})
		way = append(way, &pb.Waypoint{Column: column, Row: row})
	}
	return order("patrol", ids, arguments{"waypoints": told}), &pb.Command{Intention: &pb.Command_PatrolUnits{PatrolUnits: &pb.PatrolUnits{Units: ids, Waypoints: way}}}
}

func (b Board) guardHex(sea bool, ids ...uint64) (arguments, *pb.Command) {
	column, row := b.hex(sea)
	return order("guard", ids, arguments{"column": column, "row": row}), &pb.Command{Intention: &pb.Command_GuardUnits{GuardUnits: &pb.GuardUnits{
		Units: ids, Ward: &pb.GuardUnits_Hex{Hex: &pb.Waypoint{Column: column, Row: row}},
	}}}
}

func guardUnit(ward uint64, ids ...uint64) (arguments, *pb.Command) {
	return order("guard", ids, arguments{"ward": strconv.FormatUint(ward, 10)}),
		&pb.Command{Intention: &pb.Command_GuardUnits{GuardUnits: &pb.GuardUnits{Units: ids, Ward: &pb.GuardUnits_Unit{Unit: ward}}}}
}

func stance(name string, of pb.Stance, ids ...uint64) (arguments, *pb.Command) {
	more := arguments{}
	if name != "" {
		more["stance"] = name
	}
	return order("set_stance", ids, more), &pb.Command{Intention: &pb.Command_SetStance{SetStance: &pb.SetStance{Units: ids, Stance: of}}}
}

func embark(aboard uint64, ids ...uint64) (arguments, *pb.Command) {
	return order("embark", ids, arguments{"ship": strconv.FormatUint(aboard, 10)}),
		&pb.Command{Intention: &pb.Command_EmbarkUnits{EmbarkUnits: &pb.EmbarkUnits{Units: ids, Ship: aboard}}}
}

// disembark lands at the hex where the player's first town at the sea is, which is where ships are when they are new.
func (b Board) disembark(ids ...uint64) (arguments, *pb.Command) {
	column, row := b.hex(false)
	return order("disembark", ids, arguments{"column": column, "row": row}),
		&pb.Command{Intention: &pb.Command_DisembarkShips{DisembarkShips: &pb.DisembarkShips{Ships: ids, Column: column, Row: row}}}
}

func propose(nation string, told []any, terms []*pb.TreatyTerm) (arguments, *pb.Command) {
	return arguments{"action": "propose", "nation": nation, "terms": told},
		&pb.Command{Intention: &pb.Command_ProposeTreaty{ProposeTreaty: &pb.ProposeTreaty{Nation: nation, Terms: terms}}}
}

func counter(nation string, number uint32, told []any, terms []*pb.TreatyTerm) (arguments, *pb.Command) {
	return arguments{"action": "counter", "nation": nation, "number": number, "terms": told},
		&pb.Command{Intention: &pb.Command_CounterTreaty{CounterTreaty: &pb.CounterTreaty{Nation: nation, Number: number, Terms: terms}}}
}

func acceptTreaty(nation string, number uint32) (arguments, *pb.Command) {
	return arguments{"action": "accept", "nation": nation, "number": number},
		&pb.Command{Intention: &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: nation, Number: number}}}
}

func closeTreaty(nation string, number uint32) (arguments, *pb.Command) {
	return arguments{"action": "close", "nation": nation, "number": number},
		&pb.Command{Intention: &pb.Command_CloseTreatyProposal{CloseTreatyProposal: &pb.CloseTreatyProposal{Nation: nation, Number: number}}}
}

func declareWar(nation string) (arguments, *pb.Command) {
	return arguments{"nation": nation}, &pb.Command{Intention: &pb.Command_DeclareWar{DeclareWar: &pb.DeclareWar{Nation: nation}}}
}

func answerCall(caller, enemy string, join bool) (arguments, *pb.Command) {
	return arguments{"caller": caller, "enemy": enemy, "join": join},
		&pb.Command{Intention: &pb.Command_AnswerCall{AnswerCall: &pb.AnswerCall{Caller: caller, Enemy: enemy, Join: join}}}
}

func openTalks(nation string) (arguments, *pb.Command) {
	return arguments{"action": "open", "nation": nation}, &pb.Command{Intention: &pb.Command_OpenConference{OpenConference: &pb.OpenConference{Nation: nation}}}
}

func demand(nation string, money int64, provinces ...string) (arguments, *pb.Command) {
	return arguments{"action": "demand", "nation": nation, "money": money, "provinces": append([]string{}, provinces...)},
		&pb.Command{Intention: &pb.Command_SetDemands{SetDemands: &pb.SetDemands{Nation: nation, Money: money, Provinces: provinces}}}
}

func refuseTalks() (arguments, *pb.Command) {
	return arguments{"action": "refuse"}, &pb.Command{Intention: &pb.Command_AnswerConference{AnswerConference: &pb.AnswerConference{}}}
}

// putRule keeps artisans in a province.
func putRule(number uint32, province string, count uint32) (arguments, *pb.Command) {
	a := arguments{"action": "put", "on": true, "kind": arguments{"train_workers": arguments{"province": province, "level": "artisan", "count": count}}}
	if number > 0 {
		a["rule"] = number
	}
	return a, &pb.Command{Intention: &pb.Command_PutRule{PutRule: &pb.PutRule{Rule: number, On: true, Kind: &pb.PutRule_TrainWorkers{
		TrainWorkers: &pb.TrainWorkersRule{Province: province, Level: pb.WorkerLevel_WORKER_LEVEL_ARTISAN, Count: count},
	}}}}
}

func moveRule(number, position uint32) (arguments, *pb.Command) {
	return arguments{"action": "move", "rule": number, "position": position}, &pb.Command{Intention: &pb.Command_MoveRule{MoveRule: &pb.MoveRule{Rule: number, Position: position}}}
}

func removeRule(number uint32) (arguments, *pb.Command) {
	return arguments{"action": "remove", "rule": number}, &pb.Command{Intention: &pb.Command_RemoveRule{RemoveRule: &pb.RemoveRule{Rule: number}}}
}

// caseOf returns what makes the cases of a tool.
func caseOf(tool string) func(string, pb.CommandResultCode, func(Board) (arguments, *pb.Command)) Case {
	return func(name string, want pb.CommandResultCode, order func(Board) (arguments, *pb.Command)) Case {
		return Case{Name: name, Tool: tool, Order: order, Want: want}
	}
}

// recruitCases come first of all, because training takes a while.
func recruitCases() []Case {
	c := caseOf("recruit_units")
	return []Case{
		c("recruit", accepted, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), "archers") }),
		c("recruit a second", accepted, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), "archers") }),
		c("recruit a ship", accepted, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), ship) }),
		c("recruit a third", accepted, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), "archers") }),
		c("recruit in a province of another nation", noTarget, func(b Board) (arguments, *pb.Command) { return recruit(b.foreign(), "archers") }),
		c("recruit in a province that is not there", noTarget, func(Board) (arguments, *pb.Command) { return recruit("atlantis", "archers") }),
		c("recruit nobody", malformed, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), "") }),
		c("recruit what is not in the rules", malformed, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), "laser") }),
		c("recruit without the technology", notAble, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), "musketeers") }),
		c("move a recruit", accepted, func(b Board) (arguments, *pb.Command) { return moveRecruit(b.home(), b.recruit(), 5) }),
		c("move a recruit that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return moveRecruit(b.home(), 999, 0) }),
		c("move no recruit", malformed, func(b Board) (arguments, *pb.Command) { return moveRecruit(b.home(), 0, 0) }),
		c("cancel a recruit that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return cancelRecruit(b.home(), 999) }),
		c("cancel no recruit", malformed, func(b Board) (arguments, *pb.Command) { return cancelRecruit(b.home(), 0) }),
		c("recruit one to cancel", accepted, func(b Board) (arguments, *pb.Command) { return recruit(b.home(), "archers") }),
		c("cancel a recruit", accepted, func(b Board) (arguments, *pb.Command) { return cancelRecruit(b.home(), b.recruit()) }),
	}
}

// recruit is the last entry of the recruitment queue at home.
func (b Board) recruit() (entry uint32) {
	for _, r := range b.Own.GetEconomy().GetProvinces()[0].GetRecruitment() {
		entry = r.GetId()
	}
	return entry
}

func warCases() []Case {
	o, d, p, r := caseOf("order_units"), caseOf("disband_unit"), caseOf("propose_treaty"), caseOf("respond_treaty")
	w, a, t := caseOf("declare_war"), caseOf("answer_call"), caseOf("peace_conference")
	rules := caseOf("set_standing_orders")
	const missing = 12345
	vassal := []*pb.TreatyTerm{{Term: &pb.TreatyTerm_Annexation{Annexation: &pb.TreatyAnnexation{Vassal: pb.TreatySide_TREATY_SIDE_OTHER}}}}
	cases := []Case{
		o("march", accepted, func(b Board) (arguments, *pb.Command) { return b.march(false, b.soldier(), b.friend()) }),
		o("move into the sea", notAble, func(b Board) (arguments, *pb.Command) { return b.march(true, b.soldier()) }),
		o("move nobody", malformed, func(b Board) (arguments, *pb.Command) { return b.march(false) }),
		o("move a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return b.march(false, b.hidden()) }),
		o("move a unit of another nation", noTarget, func(b Board) (arguments, *pb.Command) { return b.march(false, b.soldier(), b.seen()) }),
		o("move a unit that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return b.march(false, missing) }),
		o("patrol", accepted, func(b Board) (arguments, *pb.Command) { return b.patrol(2, false, b.soldier()) }),
		o("patrol nowhere", malformed, func(b Board) (arguments, *pb.Command) { return b.patrol(0, false, b.soldier()) }),
		o("patrol at sea", notAble, func(b Board) (arguments, *pb.Command) { return b.patrol(1, true, b.soldier()) }),
		o("patrol with a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return b.patrol(1, false, b.hidden()) }),
		o("guard a hex", accepted, func(b Board) (arguments, *pb.Command) { return b.guardHex(false, b.soldier()) }),
		o("guard the sea", notAble, func(b Board) (arguments, *pb.Command) { return b.guardHex(true, b.soldier()) }),
		o("guard a unit", accepted, func(b Board) (arguments, *pb.Command) { return guardUnit(b.friend(), b.soldier()) }),
		o("guard itself", malformed, func(b Board) (arguments, *pb.Command) { return guardUnit(b.soldier(), b.soldier()) }),
		o("guard a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return guardUnit(b.hidden(), b.soldier()) }),
		o("guard a unit that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return guardUnit(missing, b.soldier()) }),
		o("stop", accepted, func(b Board) (arguments, *pb.Command) { return stop(b.soldier()) }),
		o("stop nobody", malformed, func(Board) (arguments, *pb.Command) { return stop() }),
		o("stop a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return stop(b.hidden()) }),
		o("stop a unit that is not there", noTarget, func(Board) (arguments, *pb.Command) { return stop(missing) }),
		o("set a stance", accepted, func(b Board) (arguments, *pb.Command) { return stance("hold", pb.Stance_STANCE_HOLD, b.soldier()) }),
		o("set no stance", malformed, func(b Board) (arguments, *pb.Command) { return stance("", 0, b.soldier()) }),
		o("set the stance of a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return stance("hold", pb.Stance_STANCE_HOLD, b.hidden()) }),
		o("land nobody", notAble, func(b Board) (arguments, *pb.Command) { return b.disembark(b.ship()) }),
		o("land from no ship", malformed, func(b Board) (arguments, *pb.Command) { return b.disembark() }),
		o("land from a ship that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return b.disembark(missing) }),
		o("land from a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return b.disembark(b.hidden()) }),
		o("board no ship", malformed, func(b Board) (arguments, *pb.Command) { return embark(0, b.soldier()) }),
		o("board a ship that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return embark(missing, b.soldier()) }),
		o("board a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return embark(b.hidden(), b.soldier()) }),
		o("board", accepted, func(b Board) (arguments, *pb.Command) { return embark(b.ship(), b.soldier()) }),
		o("attack in peace", notAble, func(b Board) (arguments, *pb.Command) { return attack(b.seen(), b.friend()) }),
		o("attack nobody", malformed, func(b Board) (arguments, *pb.Command) { return attack(0, b.friend()) }),
		o("attack a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return attack(b.hidden(), b.friend()) }),
		o("attack a unit that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return attack(missing, b.friend()) }),

		p("propose", accepted, func(b Board) (arguments, *pb.Command) { return propose(b.neighbour(), embassyTerms(24), embassy(24)) }),
		p("propose nothing", malformed, func(b Board) (arguments, *pb.Command) { return propose(b.neighbour(), []any{}, nil) }),
		p("propose to a nation that is not there", noTarget, func(Board) (arguments, *pb.Command) { return propose("atlantis", embassyTerms(24), embassy(24)) }),
		p("propose to a nation that does not play", noTarget, func(Board) (arguments, *pb.Command) { return propose("inca_empire", embassyTerms(24), embassy(24)) }),
		p("annex a nation that is no vassal", notAble, func(b Board) (arguments, *pb.Command) {
			return propose(b.neighbour(), []any{arguments{"annexation": arguments{"vassal": "other"}}}, vassal)
		}),
		r("accept", accepted, func(b Board) (arguments, *pb.Command) { return acceptTreaty(b.Rival.GetNation(), b.proposal()) }),
		r("accept a proposal that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return acceptTreaty(b.Rival.GetNation(), 999) }),
		r("accept a proposal of a nation that is not there", noTarget, func(Board) (arguments, *pb.Command) { return acceptTreaty("atlantis", 1) }),
		r("accept no proposal", malformed, func(b Board) (arguments, *pb.Command) { return acceptTreaty(b.Rival.GetNation(), 0) }),
		p("answer with other terms", accepted, func(b Board) (arguments, *pb.Command) {
			return counter(b.Rival.GetNation(), b.proposal(), []any{arguments{"payment": arguments{"payer": "other", "money": 5000, "after_hours": 1}}},
				[]*pb.TreatyTerm{{Term: &pb.TreatyTerm_Payment{Payment: &pb.TreatyPayment{
					Payer: pb.TreatySide_TREATY_SIDE_OTHER, Asset: &pb.TreatyPayment_Money{Money: 5000}, AfterHours: 1,
				}}}})
		}),
		p("answer a proposal that is not there", noTarget, func(b Board) (arguments, *pb.Command) {
			return counter(b.Rival.GetNation(), 999, embassyTerms(24), embassy(24))
		}),
		p("answer with nothing", malformed, func(b Board) (arguments, *pb.Command) {
			return counter(b.Rival.GetNation(), b.proposal(), []any{}, nil)
		}),
		r("decline", accepted, func(b Board) (arguments, *pb.Command) { return closeTreaty(b.Rival.GetNation(), b.proposal()) }),
		r("decline a proposal that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return closeTreaty(b.Rival.GetNation(), 999) }),
		r("decline no proposal", malformed, func(b Board) (arguments, *pb.Command) { return closeTreaty(b.Rival.GetNation(), 0) }),
		r("sign an alliance", accepted, func(b Board) (arguments, *pb.Command) { return acceptTreaty(b.Rival.GetNation(), b.proposal()) }),

		a("answer no call", noTarget, func(b Board) (arguments, *pb.Command) { return answerCall(b.Rival.GetNation(), b.neighbour(), true) }),
		a("answer a nation that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return answerCall("atlantis", b.neighbour(), true) }),
		a("answer nobody", malformed, func(b Board) (arguments, *pb.Command) { return answerCall("", b.neighbour(), true) }),
		a("join the war of a partner", accepted, func(b Board) (arguments, *pb.Command) { return answerCall(b.Rival.GetNation(), b.neighbour(), true) }),
		o("attack", accepted, func(b Board) (arguments, *pb.Command) { return attack(b.seen(), b.friend()) }),
		o("land", accepted, func(b Board) (arguments, *pb.Command) { return b.disembark(b.ship()) }),

		t("open a conference too soon", notAble, func(b Board) (arguments, *pb.Command) { return openTalks(b.neighbour()) }),
		t("open a conference on a nation that is not there", noTarget, func(Board) (arguments, *pb.Command) { return openTalks("atlantis") }),
		t("open a conference on nobody", malformed, func(Board) (arguments, *pb.Command) { return openTalks("") }),
		t("demand without a conference", noTarget, func(b Board) (arguments, *pb.Command) { return demand(b.neighbour(), 1000) }),
		t("demand less than nothing", malformed, func(b Board) (arguments, *pb.Command) { return demand(b.neighbour(), -1) }),
		t("demand from a nation that is not there", noTarget, func(Board) (arguments, *pb.Command) { return demand("atlantis", 1000, "somewhere") }),
		t("refuse without a conference", noTarget, func(Board) (arguments, *pb.Command) { return refuseTalks() }),

		w("declare war", accepted, func(b Board) (arguments, *pb.Command) { return declareWar(b.Rival.GetNation()) }),
		w("declare war again", notAble, func(b Board) (arguments, *pb.Command) { return declareWar(b.Rival.GetNation()) }),
		w("declare war on a nation that is not there", noTarget, func(Board) (arguments, *pb.Command) { return declareWar("atlantis") }),
		w("declare war on a nation that does not play", noTarget, func(Board) (arguments, *pb.Command) { return declareWar("inca_empire") }),
		w("declare war on nobody", malformed, func(Board) (arguments, *pb.Command) { return declareWar("") }),

		rules("add a rule", accepted, func(b Board) (arguments, *pb.Command) { return putRule(0, b.home(), 2) }),
		rules("change a rule", accepted, func(b Board) (arguments, *pb.Command) { return putRule(b.rule(), b.home(), 1) }),
		rules("change a rule that is not there", noTarget, func(b Board) (arguments, *pb.Command) { return putRule(999, b.home(), 1) }),
		rules("add a rule for a province of another nation", noTarget, func(b Board) (arguments, *pb.Command) { return putRule(0, b.foreign(), 1) }),
		rules("add a rule for a province that is not there", noTarget, func(Board) (arguments, *pb.Command) { return putRule(0, "atlantis", 1) }),
		rules("add a rule for nobody", malformed, func(b Board) (arguments, *pb.Command) { return putRule(0, b.home(), 0) }),
		rules("add a rule without a kind", malformed, func(Board) (arguments, *pb.Command) {
			return arguments{"action": "put", "on": false}, &pb.Command{Intention: &pb.Command_PutRule{PutRule: &pb.PutRule{}}}
		}),
		rules("move a rule", accepted, func(b Board) (arguments, *pb.Command) { return moveRule(b.rule(), math.MaxUint32) }),
		rules("move a rule that is not there", noTarget, func(Board) (arguments, *pb.Command) { return moveRule(999, 0) }),
		rules("move no rule", malformed, func(Board) (arguments, *pb.Command) { return moveRule(0, 0) }),
		rules("one rule too many", notAble, func(b Board) (arguments, *pb.Command) { return putRule(0, b.home(), 2) }),
		rules("remove a rule", accepted, func(b Board) (arguments, *pb.Command) { return removeRule(b.rule()) }),
		rules("remove a rule that is not there", noTarget, func(Board) (arguments, *pb.Command) { return removeRule(999) }),
		rules("remove no rule", malformed, func(Board) (arguments, *pb.Command) { return removeRule(0) }),

		d("disband a unit that the player does not see", noTarget, func(b Board) (arguments, *pb.Command) { return disband(b.hidden()) }),
		d("disband a unit that is not there", noTarget, func(Board) (arguments, *pb.Command) { return disband(missing) }),
		d("disband nobody", malformed, func(Board) (arguments, *pb.Command) { return disband(0) }),
		d("disband", accepted, func(b Board) (arguments, *pb.Command) { return disband(b.ship()) }),
	}
	for i := range cases {
		c := &cases[i]
		switch c.Name {
		case "one rule too many":
			c.Before = func(b Board) int { return rulesOfANation - len(b.Own.GetStandingOrders().GetRules()) }
		case "join the war of a partner":
			c.Meanwhile = func(b Board) *pb.Command { _, war := declareWar(b.neighbour()); return war }
		case "accept a proposal that is not there":
			c.NoTick = true
		}
		_, command := c.Order(SmallBoard())
		c.NoDryRun = command.GetSetDemands() != nil
	}
	return cases
}
