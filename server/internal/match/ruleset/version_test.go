package ruleset

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// recorded holds the state hashes of the guard match with the rules of [Version], whose second part is their fingerprint. So
// neither can change without the other. If the test asks for new ones, read "Ruleset version" in docs/design/architecture.md.
//
// A change of the guard match itself also needs new ones, and so another version, which running matches do not survive. So make
// it together with a change of the rules.
var recorded = []checkpoint{
	{300, "07831e969ccdeccdc46efebbb80f19fa15fc9841e8fcb9804bfa6671bfdfb2ea"},
	{9000, "ea7bb430133975d3ff76cb18496009ecb7accfa6c69c6ac13c2b8a63896be515"},
	{18000, "316d70541947e143e68871af5fd92b7611d7cf6e4a1b95232fcbf40dd0ab206c"},
	{27000, "a98bf5b464bc67532732f66298941d3a94cbac4a6c2153b20f25d3a33f65acde"},
	{36000, "a0bb862da5a9f773823a0718a78f9f53b65d1e876e637ea6a5be4876c914db25"},
	{37200, "5f54060d872cdd67a3bf6fcd7a5ce19eeb2b5baba6910bfa79d1437693e5a3e7"},
}

// checkpoint is the state hash of the guard match after a tick. Several of them show when the rules begin to differ.
type checkpoint struct {
	tick kernel.Tick
	hash string
}

const (
	// checkEvery is half an hour.
	checkEvery = kernel.Tick(kernel.Governance) / 2
	// firstCheck comes after the first tick of the economy.
	firstCheck = kernel.Tick(kernel.Economy)
	// lastTick comes after a siege that takes 2 hours and the vote of a Congress.
	lastTick kernel.Tick = 37_200
)

// fingerprint is the second part of the version of the rules that give these hashes.
func fingerprint(list []checkpoint) string {
	all := sha256.New()
	for _, c := range list {
		_, _ = fmt.Fprintln(all, c.tick, c.hash)
	}
	return hex.EncodeToString(all.Sum(nil))[:12]
}

// raise returns what to do when the guard match gives other hashes than those that are recorded.
func raise(version string, played []checkpoint) string {
	number, _, _ := strings.Cut(version, "-")
	n, _ := strconv.Atoi(number)
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, `The rules are not those of version %s any more. If you did not mean to change them, find out why they did.
If you did, matches that began with the old rules must not go on with these. A change of only content/ can get here too, and
needs the same steps. See "Ruleset version" in docs/design/architecture.md.

1. Raise the version in server/internal/match/ruleset/ruleset.go:

const Version = "%d-%s"

2. Record the new hashes in server/internal/match/ruleset/version_test.go:

var recorded = []checkpoint{
`, version, n+1, fingerprint(played))
	for _, c := range played {
		_, _ = fmt.Fprintf(&b, "\t{%d, %q},\n", c.tick, c.hash)
	}
	b.WriteString("}\n")
	return b.String()
}

// The version and the recorded hashes belong together, so nobody can change one of them alone.
func TestVersionBelongsToTheRecordedHashes(t *testing.T) {
	t.Parallel()
	number, end, _ := strings.Cut(Version, "-")
	if n, err := strconv.Atoi(number); err != nil || n < 1 || strconv.Itoa(n) != number {
		t.Errorf("version %q does not begin with a number", Version)
	}
	if want := fingerprint(recorded); end != want {
		t.Errorf("version %q must end in -%s, the fingerprint of the recorded hashes. Raise its number too", Version, want)
	}
}

// Whatever is changed, another version comes out of it.
func TestFingerprint(t *testing.T) {
	t.Parallel()
	list := []checkpoint{{300, "aa"}, {600, "bb"}}
	seen := map[string]bool{fingerprint(list): true}
	for name, other := range map[string][]checkpoint{
		"another hash": {{300, "aa"}, {600, "bc"}}, "another tick": {{300, "aa"}, {601, "bb"}}, "fewer": {{300, "aa"}}, "none": nil,
	} {
		if seen[fingerprint(other)] {
			t.Errorf("%s: the same fingerprint", name)
		}
		seen[fingerprint(other)] = true
	}
	text := raise("9-0123456789ab", list)
	for _, want := range []string{"not those of version 9-0123456789ab", `const Version = "10-` + fingerprint(list) + `"`, "\t{300, \"aa\"},\n\t{600, \"bb\"},\n}"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in\n%s", want, text)
		}
	}
}

// TestVersionIsRaisedWithTheRules plays a match and fails if its state is another one than that with the rules of [Version].
// It can only notice rules that the match touches, see [script] and [notInTheScript].
func TestVersionIsRaisedWithTheRules(t *testing.T) {
	t.Parallel()
	loaded, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	// The state has the hash of the game data. Without it, a corrected source or name changes nothing here.
	set := *loaded
	set.Hash = content.Hash{}
	g := newGuard(t, New(&set))
	played := g.play()
	g.checkEvents()
	if slices.Equal(played, recorded) || t.Failed() { // A command that is refused comes first.
		return
	}
	for i, c := range played {
		if i >= len(recorded) || c != recorded[i] {
			t.Errorf("the state differs at tick %d, and maybe before", c.tick)
			break
		}
	}
	t.Error(raise(Version, played))
}

// guard is the match that shows whether the rules are still the same: six players, all minor nations, the real map and
// the real numbers. A year lasts 1,440 ticks, as in a match of a day, so that research and a Congress come to an end.
//
// Bots do not play in it. What they think is no rule: their commands are in the log like those of players.
type guard struct {
	*state.Match
	t *testing.T
}

// seats are the nations of the guard match, from seat 1.
var seats = []string{"england", "france", "castile_and_aragon", "portugal", "venice", "austria"}

// newGuard returns the match at tick 0 with armies in place and a war, as a snapshot gives it back. So Restore is under
// guard as well, and the nations see the armies.
func newGuard(t *testing.T, rules match.Rules) guard {
	t.Helper()
	setup := match.Setup{Seed: []byte("sixteen byte seed"), Seats: map[kernel.Seat]string{}, Days: 1, EndTick: lastTick}
	for i, nation := range seats {
		setup.Seats[kernel.Seat(i+1)] = nation //nolint:gosec // Few.
	}
	game, err := rules.New(setup)
	if err != nil {
		t.Fatal(err)
	}
	g := guard{game.(*state.Match), t}
	for _, nation := range seats {
		g.give(nation, economy.Money, 3_000_000)
		for _, good := range []economy.Asset{
			"arms", "bronze", "copper", "fabric", "grain", "gunpowder", "horses", "iron", "lumber", "paper", "steel", "timber", "tools", "wool",
		} {
			g.give(nation, good, 200_000)
		}
	}
	g.put("castile_and_aragon", "swordsmen", 5, "toulouse")
	g.put("castile_and_aragon", "lancers", 2, "toulouse")
	g.put("castile_and_aragon", "catapults", 1, "toulouse")
	g.put("castile_and_aragon", "crossbowmen", 2, "zaragoza")
	g.put("france", "archers", 4, "toulouse")
	g.put("france", "swordsmen", 2, "bordeaux")
	g.put("france", "galleys", 1, "bordeaux")
	g.put("england", "carracks", 3, "bordeaux")
	g.put("england", "carracks", 2, "lisbon")
	g.put("england", "pikemen", 3, "london")
	g.put("england", "merchant_ships", 1, "london")
	g.put("portugal", "pikemen", 1, "lisbon")
	g.put("austria", "pikemen", 2, "vienna")
	g.put("austria", "catapults", 1, "vienna")
	if err := g.State().Wars.Declare(0, g.nation("castile_and_aragon"), g.nation("france"), true); err != nil {
		t.Fatal(err)
	}
	pack, err := g.Capture()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := pack()
	if err != nil {
		t.Fatal(err)
	}
	if game, err = rules.Restore(snapshot, setup.EndTick); err != nil {
		t.Fatal(err)
	}
	g.Match = game.(*state.Match)
	return g
}

// play runs the match with the commands of the script to its end.
func (g guard) play() (played []checkpoint) {
	g.t.Helper()
	next := 0
	for g.Tick() < lastTick {
		for ; next < len(script) && script[next].after == g.Tick(); next++ {
			g.send(next)
		}
		if err := g.Step(); err != nil {
			g.t.Fatal(err)
		}
		if g.Tick()%kernel.Tick(kernel.Economy) == 0 && len(g.Audit()) != 0 {
			g.t.Fatalf("the ledger does not add up at tick %d: %+v", g.Tick(), g.Audit())
		}
		for _, o := range g.Outcomes() {
			if o.Result != kernel.Accepted {
				s := script[int(o.ID[0])<<8|int(o.ID[1])]
				g.t.Errorf("the rules refuse a command of the guard match with result %d. Change script_test.go so that it covers the same:\n%d %s %s",
					o.Result, s.after, s.nation, s.json)
			}
		}
		if tick := g.Tick(); tick == firstCheck || tick%checkEvery == 0 || tick == lastTick {
			hash, err := g.Hash()
			if err != nil {
				g.t.Fatal(err)
			}
			played = append(played, checkpoint{tick, hash.String()})
		}
	}
	if next < len(script) {
		g.t.Fatalf("the script is out of order at %+v", script[next])
	}
	return played
}

// send gives the match a command of the script, whose place is the ID.
func (g guard) send(place int) {
	g.t.Helper()
	s := script[place]
	seat := kernel.Seat(slices.Index(seats, s.nation) + 1) //nolint:gosec // Few.
	var command pb.Command
	if err := protojson.Unmarshal([]byte(g.fill(seat, s.json)), &command); err != nil {
		g.t.Fatalf("%s: %v", s.json, err)
	}
	payload, err := proto.Marshal(&command)
	if err != nil {
		g.t.Fatal(err)
	}
	id := kernel.CommandID{byte(place >> 8), byte(place)} //nolint:gosec // Two halves.
	if receipt, err := g.Submit(seat, id, payload); err != nil || receipt.Result != kernel.Waiting {
		g.t.Fatalf("%s: %+v, %v", s.json, receipt, err)
	}
}

// checkEvents makes sure that the match still has what makes it a good guard, whatever its hashes are.
func (g guard) checkEvents() {
	g.t.Helper()
	for _, want := range []struct {
		nation string
		about  vision.About
	}{
		{"france", vision.About{Kind: vision.TownLost, Nation: "castile_and_aragon", Province: "toulouse"}},
		{"france", vision.About{Kind: vision.CapitalBesieged, Nation: "england", Province: "paris"}},
		{"france", vision.About{Kind: vision.CargoLost, Thing: "iron"}},
		{"venice", vision.About{Kind: vision.WarJoined, Enemy: "england"}},
		{"venice", vision.About{Kind: vision.SpyCaught, Nation: "austria"}},
		{"venice", vision.About{Kind: vision.NationEliminated, Nation: "portugal"}},
		{"england", vision.About{Kind: vision.TechnologyLearned, Thing: "gunpowder"}},
	} {
		journal, _ := g.Journal(kernel.Seat(slices.Index(seats, want.nation) + 1)) //nolint:gosec // Few.
		if !slices.ContainsFunc(journal, func(e vision.Entry) bool { return e.About == want.about }) {
			g.t.Errorf("the journal of %s lacks %+v. Change the guard match so that it happens again", want.nation, want.about)
		}
	}
	if end, over := g.Over(); !over || !end.TimeUp {
		g.t.Errorf("the match ended with %+v, %t", end, over)
	}
}

// notInTheScript are the kinds of commands that the guard match cannot have, with the reason.
var notInTheScript = map[string]string{
	"open_conference":   "a war must have lasted 12 hours",
	"set_demands":       "it needs a conference",
	"answer_conference": "it needs a conference",
	"choose_event":      "content/events is empty",
}

// Every kind of command is in the script or has a reason why not, so a new one makes this fail until somebody decides.
func TestScriptHasEveryKindOfCommand(t *testing.T) {
	t.Parallel()
	used := map[string]bool{}
	for _, s := range script {
		name := regexp.MustCompile(`^\{"(\w+)"`).FindStringSubmatch(s.json)
		if name == nil {
			t.Fatalf("no command in %s", s.json)
		}
		used[name[1]] = true
	}
	fields := (&pb.Command{}).ProtoReflect().Descriptor().Oneofs().ByName("intention").Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if reason := notInTheScript[string(field.Name())]; used[field.JSONName()] == (reason != "") {
			t.Errorf("%s: in the script %t, reason why not %q", field.Name(), used[field.JSONName()], reason)
		}
	}
}

func (g guard) nation(key string) world.NationID {
	for n := range g.State().World.Nations() {
		if n.Key == key {
			return n.ID
		}
	}
	g.t.Fatalf("no nation %s", key)
	return 0
}

func (g guard) town(province string) world.Hex {
	for p := range g.State().World.Provinces() {
		if town, ok := g.State().World.Town(p.Town); ok && p.Key == province {
			return town.Hex
		}
	}
	g.t.Fatalf("no town in %s", province)
	return world.Hex{}
}

// put gives a nation units in a town, or ships on the nearest water.
func (g guard) put(nation, kind string, count int, province string) {
	at := g.town(province)
	if unit, _ := g.State().World.Content().Units.Get(kind); unit.Naval() {
		for radius := 1; !g.State().World.Tile(at).Terrain.IsSea(); radius++ {
			for _, h := range at.Range(radius) {
				if g.State().World.Tile(h).Terrain.IsSea() {
					at = h
					break
				}
			}
		}
	}
	for range count {
		if _, err := g.State().Military.AddUnit(g.State().World, g.nation(nation), kind, at); err != nil {
			g.t.Fatal(err)
		}
	}
}

// give creates goods or money, in thousandths.
func (g guard) give(nation string, asset economy.Asset, amount kernel.Quantity) {
	if err := g.State().Ledger.Move(economy.Transfer{
		From: economy.Outside, To: economy.NationAccount(g.nation(nation)), Asset: asset, Amount: amount, Reason: economy.Endowment,
	}); err != nil {
		g.t.Fatal(err)
	}
}

// step is a command of the guard match. Its JSON can have these words, which [guard.fill] replaces by what the seat sees:
//
//	$own(archers)           the IDs of its units of a type
//	$one(archers)           the ID of the first of them
//	$foe(france archers)    the ID of the first unit of a type of another nation
//	$at(rouen)              the column and row of a town
//	$beside(rouen)          those of the hex east of it
//	$from(france)           the nation and the number of the newest open treaty with it, or the newest signed one if there is none
//	$offer                  the ID of its newest offer
type step struct {
	after  kernel.Tick
	nation string
	json   string
}

var word = regexp.MustCompile(`\$(\w+)(?:\(([^)]*)\))?`)

func (g guard) fill(seat kernel.Seat, text string) string {
	view, _ := g.View(seat)
	ids := func(owner, kind string) (list []string) {
		for _, u := range view.GetUnits() {
			if u.GetOwner() == owner && u.GetType() == kind {
				list = append(list, strconv.Quote(strconv.FormatUint(u.GetId(), 10)))
			}
		}
		if len(list) == 0 {
			g.t.Fatalf("tick %d: seat %d sees no %s of %s", g.Tick(), seat, kind, owner)
		}
		return list
	}
	return word.ReplaceAllStringFunc(text, func(found string) string {
		parts := word.FindStringSubmatch(found)
		switch name, of := parts[1], parts[2]; name {
		case "own":
			return "[" + strings.Join(ids(view.GetNation(), of), ",") + "]"
		case "one":
			return ids(view.GetNation(), of)[0]
		case "foe":
			owner, kind, _ := strings.Cut(of, " ")
			return ids(owner, kind)[0]
		case "at":
			h := g.town(of)
			return fmt.Sprintf(`"column": %d, "row": %d`, h.Col(), h.Row())
		case "beside":
			h := g.town(of)
			return fmt.Sprintf(`"column": %d, "row": %d`, h.Col()+1, h.Row())
		case "from":
			number, open := uint32(0), false
			for _, x := range view.GetTreaties().GetTreaties() {
				if x.GetNation() == of && (!open || !x.GetSigned()) {
					number, open = x.GetNumber(), !x.GetSigned()
				}
			}
			return fmt.Sprintf(`"nation": %q, "number": %d`, of, number)
		case "offer":
			offers := view.GetMarket().GetOwnOffers()
			if len(offers) == 0 {
				g.t.Fatalf("tick %d: seat %d has no offer", g.Tick(), seat)
			}
			return strconv.Quote(strconv.FormatUint(offers[len(offers)-1].GetId(), 10))
		}
		g.t.Fatalf("no word %s", found)
		return ""
	})
}
