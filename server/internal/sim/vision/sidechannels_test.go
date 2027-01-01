package vision

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// sideChannels lists the tests of each row of the table of side channels in docs/design/anti-cheat.md, by the first cell of
// the row: the package, from server/internal, and the test. Each of them fails when the protection of its row, or its part
// of that protection, is removed. A test is in the package that has the protection, so many are not in this one.
//
// A new row needs a test. Before adding it here, break the protection and see the test fail.
var sideChannels = map[string][]string{
	"Sequential IDs reveal how many units exist":                               {"sim/vision TestIssuerIsReversible", "sim/vision TestSeedDecidesIDs", "sim/vision TestIDs"},
	"Following one unit by ID through fog":                                     {"sim/vision TestIDs", "sim/vision TestContacts"},
	`Error text ("blocked by enemy fort")`:                                     {"sim/vision TestUnknownIDs", "sim/state TestOrderCommands", "sim/state TestEconomyCommands"},
	"Paths bending around unseen objects":                                      {"sim/vision TestKnown", "sim/vision TestHiddenThingsChangeNothing", "sim/military TestWayAroundWhatIsSeenLate"},
	"A unit follows its target through fog":                                    {"sim/vision TestContacts", "sim/military TestLostTarget"},
	"A full hex or a unit that reacts reveals others":                          {"sim/military TestGroupsSpread", "sim/vision TestContacts"},
	"Orders and stances of a unit in sight":                                    {"sim/vision TestOrdersAreForTheOwner"},
	"What a unit in sight had when it was new, and whether it lacks gunpowder": {"sim/vision TestFullStrengthIsForTheOwner", "sim/vision TestSupplyIsForTheOwner"},
	"Recruitment and the reach of supply":                                      {"sim/military TestReportRecruits", "sim/state TestReachIsByTheExploredMap"},
	"Morale and strength of a unit in sight":                                   {"sim/vision TestStrengthIsForTheOwner"},
	"Whom units strike, and how a unit went": {
		"sim/vision TestStrikesAreForTheOwnerOfTheStriker", "sim/vision TestHowAUnitWentIsForTheOwner", "sim/state TestNonInterference",
	},
	"A strike that is left out tells that its target fell":                    {"sim/vision TestNoStrikesNearAUnitThatIsGone", "sim/state TestAStrikeDoesNotTellThatItsTargetFell"},
	"Luck in a fight tells that others fight elsewhere":                       {"sim/military TestOrderDoesNotMatter"},
	"How soon a unit starts tells how busy others are":                        {"sim/military TestSearchesOfOthersCostNothing"},
	`"Why can I not build here?" reveals a deposit`:                           {"sim/economy TestHiddenDepositLooksLikeNone"},
	"A survey reveals a deposit before it ends":                               {"sim/state TestFeedsDifferOnlyOnceASurveyEnds"},
	"Another nation's surveys reveal where the minerals are":                  {"sim/economy TestFindingsBelongToTheNation", "sim/vision TestSurveyShowsOnlyToItsNation"},
	"Numbers of building orders reveal what the last owner ordered":           {"sim/economy TestHandOver", "sim/military TestLostProvinceDropsTheQueue"},
	"Load or unrest tells how another nation is doing":                        {"sim/economy TestReportOfANation"},
	"Units aboard reveal where an army is":                                    {"sim/vision TestWhoIsAboard", "sim/vision TestPassengersOfAnAllyAreUnseen", "sim/vision TestPassengersDoNotBlock"},
	"Build refused because of an unseen unit":                                 {"sim/state TestUnseenUnitsRefuseNothing"},
	"A loan or subsidy tells about the other nation's treasury":               {"sim/vision TestContractsHideTheTreasury"},
	"A refused loan reveals the other side's debts":                           {"sim/diplomacy TestLimitOfLoans"},
	"An embassy tells too much about its host":                                {"sim/diplomacy TestEmbassyFigures", "sim/state TestEmbassyShowsRoundedFigures"},
	"A refused agreement reveals the other side's treaties":                   {"sim/diplomacy TestRefusalsHideTreatiesWithOthers"},
	"A failed treaty reveals an empty treasury":                               {"sim/diplomacy TestProposerLearnsNothing"},
	"Treaty numbers reveal how much others negotiate":                         {"sim/diplomacy TestPapers"},
	"A refused technology treaty reveals what the other nation knows":         {"sim/diplomacy TestProposerLearnsNothingAboutTechnology"},
	"Spies, missions and counter-spies of others":                             {"sim/vision TestSpiesOfOthersAreNotSent", "sim/espionage TestScout"},
	"A refused mission reveals what is hidden":                                {"sim/state TestSpyCommands", "sim/espionage TestSteal"},
	"Research, queue and knowledge of others":                                 {"sim/tech TestNationsStartWithTheirPackage", "sim/vision TestTechnologyOfABusyMatch"},
	"Market offers reveal location or wealth":                                 {"sim/vision TestMarketInTheView"},
	"An offer for certain partners reveals a secret deal":                     {"sim/trade TestReport"},
	"Public prices reveal secret trades":                                      {"sim/trade TestPrices"},
	"Cargo reveals who trades with whom":                                      {"sim/trade TestReport", "sim/trade TestWhoReadsOfARaid"},
	"Tariffs and embargoes between others reveal their relations":             {"sim/trade TestPoliciesBetweenOthersAreNotReported"},
	"A refused offer reveals a stock":                                         {"sim/trade TestPostRefuses", "sim/trade TestCancel"},
	"Travel time reveals borders, units or blockades":                         {"sim/trade TestTravelTimeIsOnlyTheTerrain"},
	"A blockade or raid reveals ships or ports out of sight":                  {"sim/vision TestBlockadesAreForTheirSides", "sim/state TestUnseenRaiderIsNotNamed"},
	"War points or demands in a peace conference reveal hidden units or land": {"sim/military TestFelled", "sim/diplomacy TestOneProvinceAndSeveralDemands", "sim/diplomacy TestPointsForUnits"},
	"Scores reveal army size":                                                 {"sim/victory TestBands", "sim/victory TestBoardShowsOldSamples"},
	"A historical event tells which of its conditions held": {
		"sim/events TestWhoHearsOfAnEvent", "sim/events TestConditionsThatOthersMayNotKnow",
		"sim/state TestEventsAreSecretToOthers", "sim/state TestAnEventHidesItsConditions",
	},
	"A question, or the answer to it, tells what another nation decides": {"sim/events TestWhoHearsOfAnEvent", "sim/state TestAnswerInTheViews"},
	"A refused answer to an event reveals that it asks somebody else":    {"sim/state TestAnswersToEventsOfOthers"},
	"Sounds or alerts from hidden places":                                {"sim/vision TestJournalsInUpdates"},
	"An email tells more than the game, or tells somebody else":          {"match TestNewsComesFromTheJournal", "notify TestMessageNamesNobody"},
	"Online status": {"httpapi TestNobodyLearnsWhoIsOnline", "gateway TestNobodyHearsOfAVisit"},
	"An agent's connection or activity is visible to others":                      {"../cmd/gameserver TestNobodyLearnsWhetherAnAgentPlays", "httpapi TestAgents"},
	"Pages, cursors or sizes of an agent's answers count something hidden":        {"sim/state TestNonInterference", "mcpserver TestCursors", "mcpserver TestPagesOfAViewThatChanges"},
	"An error of an agent's tool reveals a match, a province or a grant":          {"mcpserver TestRefusalsLookTheSame", "mcpserver TestNoViewOfAMatch", "mcpserver TestRegions"},
	"An agent learns of a change before a browser could, or by asking more often": {"match TestLookIsTheFirstMessageOfAViewer", "../cmd/gameserver TestAgentSeesWhatTheBrowserSees"},
	"An agent that reads counts as its player being there":                        {"match TestLookIsNoVisit", "../cmd/gameserver TestNobodyLearnsWhetherAnAgentPlays"},
	"A dry run of an agent tells what is hidden, or lets it probe without a trace": {
		"sim/state TestTryTellsNothingHidden", "sim/state TestNonInterference", "gateway TestTriesCost",
	},
	"A repeated order of an agent tells what somebody else has ordered":    {"gateway TestAnIDIsForOneOrder"},
	"What an agent asks its player to confirm is seen by others":           {"../cmd/gameserver TestAnAgentCannotCede"},
	"What an agent reads of the chat tells of messages or mutes of others": {"../cmd/gameserver TestTheAgentReadsTheChatOfTheBrowser", "mcpserver TestMessagesInPages"},
	"A message shows that an agent wrote it":                               {"../cmd/gameserver TestAnAgentWritesLikeTheBrowser"},
	"Map seed":                                                             {"httpapi TestNoAnswerHasTheSeedOrAHash", "gateway TestNoMessageHasTheSeedOrAHash", "gateway TestNoFieldForTheSeedOrAHash"},
	"Replays":                                                              {"httpapi TestMatchResults"},
	"A move of the capital, or where it is now":                            {"sim/vision TestCapitalMoveShowsOnlyToItsNation", "sim/state TestCapitalCommands", "sim/state TestNonInterference"},
	"State hashes":                                                         {"httpapi TestNoAnswerHasTheSeedOrAHash", "gateway TestNoMessageHasTheSeedOrAHash", "gateway TestNoFieldForTheSeedOrAHash"},
	"Logs, metrics and debug endpoints":                                    {"../cmd/gameserver TestServesWithoutDatabaseAndShutsDown"},
	"Message size or timing":                                               {"gateway TestViewsAtAFixedPace", "sim/vision TestHiddenThingsChangeNothing"},
}

// allianceRows lists the tests of each row of the table under "What an alliance shows" in the same document, as in sideChannels.
// Each of them fails when an ally is given more than its row says. What the table does not name, such as contracts, votes,
// historical events and the journal, is in TestAnAllianceSharesOnlySight too, which fails for a new part of the view.
var allianceRows = map[string][]string{
	"IDs": {"sim/vision TestAlliesSeeWithTheirOwnEyes", "sim/vision TestSharedVisionEqualsRecomputed"},
	"Following units through fog, attack orders": {"sim/vision TestSharedVisionEqualsRecomputed", "sim/state TestAttackOnWhatAnAllySaw"},
	"Errors": {"sim/state TestSharedVisionEndsWithTheAlliance"},
	"Paths, reactions, retreat, standing orders":    {"sim/vision TestWaysFollowTheJointSight", "sim/vision TestSharedVisionEqualsRecomputed"},
	"Reach of supply, known owners, causes for war": {"sim/vision TestSupplyReachFollowsAllies", "sim/vision TestAlliesSeeWithTheirOwnEyes"},
	"Orders, stance, route, morale, supply and exact strength of an ally's units, and who is aboard": {
		"sim/state TestAnAllianceSharesOnlySight", "sim/vision TestPassengersOfAnAllyAreUnseen",
	},
	"Whom units strike, and how a unit went": {
		"sim/state TestAnAllianceSharesOnlySight", "sim/vision TestStrikesAreForTheOwnerOfTheStriker", "sim/vision TestHowAUnitWentIsForTheOwner",
	},
	"Economy, deposits, surveys, unrest, research, offers, tariffs": {"sim/state TestAnAllianceSharesOnlySight"},
	"Spies":           {"sim/vision TestAlliesSeeWithTheirOwnEyes", "sim/state TestAnAllianceSharesOnlySight"},
	"Sieges":          {"sim/vision TestSiegesAreSecretToAllies", "sim/state TestAnAllianceSharesOnlySight"},
	"Embassy figures": {"sim/state TestEmbassyOfAnAllyIsRounded"},
	"Message size":    {"sim/state TestNonInterference"},
}

// tableRows returns the first cells of the first table with a head in a section of docs/design/anti-cheat.md.
func tableRows(t *testing.T, section, head string) (rows []string) {
	t.Helper()
	doc, err := os.ReadFile("../../../../docs/design/anti-cheat.md")
	if err != nil {
		t.Fatal(err)
	}
	_, text, ok := strings.Cut(string(doc), "\n### "+section+"\n")
	if !ok {
		t.Fatalf("no section %q", section)
	}
	text, _, _ = strings.Cut(text, "\n### ")
	_, table, ok := strings.Cut(text, head+"\n| --- | --- |\n")
	if !ok {
		t.Fatalf("no table in %q", section)
	}
	for line := range strings.Lines(table) {
		if !strings.HasPrefix(line, "|") {
			break
		}
		rows = append(rows, strings.TrimSpace(strings.Split(line, "|")[1]))
	}
	return rows
}

// Every row of these tables has tests that exist, so a new one makes this fail until somebody writes them.
func TestEverySideChannelHasATest(t *testing.T) {
	t.Parallel()
	checkRows(t, tableRows(t, "Side channels", "| Leak | Rule |"), sideChannels)
	checkRows(t, tableRows(t, "What an alliance shows", "| Side channel | What an alliance changes |"), allianceRows)
}

func checkRows(t *testing.T, rows []string, listed map[string][]string) {
	t.Helper()
	for i, row := range rows {
		if len(listed[row]) == 0 {
			t.Errorf("no test for %q", row)
		}
		if slices.Contains(rows[:i], row) {
			t.Errorf("two rows are called %q", row)
		}
	}
	sources := map[string]string{} // By package.
	for row, tests := range listed {
		if !slices.Contains(rows, row) {
			t.Errorf("%q is not in the table", row)
		}
		for _, test := range tests {
			dir, name, _ := strings.Cut(test, " ")
			if sources[dir] == "" {
				sources[dir] = testsIn(t, dir)
			}
			if !strings.Contains(sources[dir], "\nfunc "+name+"(t *testing.T) {\n") {
				t.Errorf("%q: there is no %s in %s", row, name, dir)
			}
		}
	}
}

// testsIn returns the source of all tests of a package.
func testsIn(t *testing.T, dir string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("../..", dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, file := range files {
		source, err := os.ReadFile(file) //nolint:gosec // A file of this repository.
		if err != nil {
			t.Fatal(err)
		}
		all.Write(source)
	}
	return all.String()
}
