package state

import (
	"fmt"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/calendar"
	"github.com/dobizz/imperyalismo/server/internal/sim/diplomacy"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/effects"
	"github.com/dobizz/imperyalismo/server/internal/sim/espionage"
	"github.com/dobizz/imperyalismo/server/internal/sim/events"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/military"
	"github.com/dobizz/imperyalismo/server/internal/sim/orders"
	"github.com/dobizz/imperyalismo/server/internal/sim/tech"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// State is everything that the rules of a match work on. It is secret: players get only what
// [Match.View] returns.
type State struct {
	World     *world.World
	Ledger    *economy.Ledger
	Economy   *economy.Economy
	Military  *military.Military
	Market    *trade.Market
	Relations *diplomacy.Relations
	Treaties  *diplomacy.Treaties
	Tech      *tech.Tech
	Espionage *espionage.Espionage
	// Wars says who is at war, and since when.
	Wars *diplomacy.Wars
	// Duties holds the notices of war and the calls to arms.
	Duties *diplomacy.Duties
	// Conferences holds the peace conferences.
	Conferences *diplomacy.Conferences
	// Courts holds the favour and the fate of the minor nations.
	Courts *diplomacy.Courts
	// Congress holds the votes of the nations.
	Congress *diplomacy.Congress
	// Annals remembers the nations that were annexed.
	Annals *diplomacy.Annals
	// Roll remembers the nations that have lost the game, and the end of the match.
	Roll *victory.Roll
	// Board holds the bands of the scores and the places of the seasons until players may see them.
	Board *victory.Board
	// Archive holds exact scores and what else the results of the match tell. It is secret until the match is over, so
	// books does not give it to vision.
	Archive *victory.Archive
	// Standing holds the reserves and standing orders of the nations.
	Standing *orders.Book
	// Calendar says which game year it is. It never changes.
	Calendar calendar.Calendar
	Events   *events.Events

	// seats holds the nation of each seat, from seat 1. An empty seat has nation 0.
	seats [kernel.MaxSeats]world.NationID

	// endTick is the last tick of a timed match, or 0. It is not coded: like the seats and the seed it is a fact about the
	// match that the server knows and that never changes, and so snapshots from before it was needed have it too.
	endTick kernel.Tick

	// vision is that of the match, for commands that name a unit by the ID that the player sees. The system
	// saves its own memory, so it is not coded here.
	vision *vision.System

	// atWar says whether the second nation is hostile to the first, in place of the wars. It is nil in a match,
	// where Wars answers. Only tests set it.
	atWar func(nation, other world.NationID) bool
}

// ownUnit returns the unit that a nation means by an ID from its view, if the nation owns it. It does not
// say whether a unit is foreign, out of sight, or missing.
func (s *State) ownUnit(nation world.NationID, id uint64) (world.Unit, bool) {
	server, _ := s.vision.Vision().Unit(nation, id) // 0 if there is none, which no unit has.
	u, ok := s.World.Unit(server)
	return u, ok && u.Owner == nation
}

// blank returns a state for a snapshot to be read into.
func blank(set *content.Set) *State {
	return &State{World: world.Blank(set), Ledger: economy.NewLedger(set)}
}

// books returns what vision shows each nation of its own economy.
func (s *State) books() vision.Books {
	return vision.Books{
		Economy: s.Economy, Ledger: s.Ledger, Marches: s.Military, Orders: s.Military, Supplies: s.Military,
		Market: marketBook{s}, Tech: s.Tech, Espionage: s.Espionage, Embassies: s.Treaties,
		Contracts: s.Treaties, Sieges: s.Military, Blockades: blockadeBook{s}, Standing: s.Standing, Wars: s.Wars,
		Armies: armyBook{s}, Duties: dutyBook{s}, Relations: s.Relations, Treaties: s.Treaties, Peace: peaceBook{s},
		Minors: s.Courts, Vassals: vassalBook{s}, Eliminations: s.Roll, Congress: congressBook{s},
		Scoreboard: s.Board, Events: eventBook{s}, News: newsBook{s},
	}
}

// newsBook hands over to vision what happened in a tick. Reading it forgets it.
type newsBook struct{ state *State }

func (b newsBook) Acts() []orders.Act         { return b.state.Standing.TakeActs() }
func (b newsBook) Deals() []trade.Deal        { return b.state.Market.TakeDeals() }
func (b newsBook) Ended() []military.Ended    { return b.state.Military.TakeEnded() }
func (b newsBook) Strikes() []military.Strike { return b.state.Military.TakeStrikes() }

// armyBook shows vision what a nation recruits and where its supply reaches.
type armyBook struct{ state *State }

func (b armyBook) Recruits(nation world.NationID, at world.Province) []military.RecruitReport {
	return b.state.Military.ReportRecruits(b.state.Economy, b.state.Ledger, nation, at)
}

func (b armyBook) Harbour(id world.ProvinceID) bool { return b.state.Military.Harbour(id) }

func (b armyBook) Terms(nation world.NationID) []military.Terms {
	return b.state.Military.Terms(nation)
}

func (b armyBook) Allies(nation world.NationID) uint64 { return b.state.Treaties.Allies(nation) }

func (b armyBook) Revision() uint64 { return b.state.Military.Revision() }

func (b armyBook) Reach(nation world.NationID) military.Reach {
	return b.state.Military.Reach(b.state.World, b.state.Economy, b.state.sight(), nation)
}

// connect makes what the nations know count in the economy, the military and the treaties.
func (s *State) connect() {
	s.Treaties.Teach(s.Tech)
	s.Treaties.UseBank(s.Economy)
	s.Economy.Keep(s.Standing.Reserve)
	s.Treaties.UseWars(s.Wars)
	s.Treaties.UseRealm(realm{s})
	s.Conferences.UseCongress(s.Congress.Recognised)
	s.Tech.Follow(func(nation world.NationID, fx *effects.Effects) {
		s.Economy.SetEffects(nation, fx)
		s.Military.SetEffects(s.World, nation, fx)
	})
}

// known returns the map as a nation knows it, which is all that a way may depend on.
func (s *State) known(nation world.NationID) world.Knowledge {
	return s.vision.Vision().Known(nation, nil) // Nothing blocks yet: units pass through each other.
}

// sight returns what the nations know and how they stand to each other, for the units that act on it.
func (s *State) sight() military.Sight {
	hostile, peaceful := s.atWar, false
	if hostile == nil {
		hostile, peaceful = s.Wars.AtWar, !s.Wars.Any()
	}
	var allied func(nation, other world.NationID) bool // Nil without alliances, which saves many questions.
	if s.Treaties.AnyAlliance() {
		allied = s.Treaties.Allied
	}
	return military.Sight{
		Known: s.known, Contacts: s.vision.Vision().Contacts, Hostile: hostile, Peaceful: peaceful,
		Targets: s.vision.Vision().Targets, Allied: allied, Owner: s.vision.Vision().KnownOwner,
		Occupier: s.vision.Vision().KnownOccupier, Fortified: s.Economy.Fortified,
	}
}

// newRelations returns relations without history between all nations in the world.
func newRelations(w *world.World) (*diplomacy.Relations, error) {
	var ids []world.NationID
	for n := range w.Nations() {
		ids = append(ids, n.ID)
	}
	return diplomacy.NewRelations(w.Content(), ids)
}

// Nation returns the nation that a seat plays, and whether there is one. There is none any more once the nation has lost
// the game, so the player sees and does nothing in the match from then on.
func (s *State) Nation(seat kernel.Seat) (world.NationID, bool) {
	if seat < 1 || seat > kernel.MaxSeats {
		return 0, false
	}
	id := s.seats[seat-1]
	_, lost := s.Roll.Fall(id)
	return id, id != 0 && !lost
}

// State implements [kernel.Stateful].
func (s *State) State(c *kernel.Coder) {
	s.World.State(c)
	codeBinary(c, "ledger", s.Ledger)
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Relations, err = newRelations(s.World); err != nil {
			c.Fail("relations: %v", err)
		}
	}
	codeBinary(c, "relations", s.Relations)
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Economy, err = economy.New(s.World); err != nil {
			c.Fail("economy: %v", err)
		}
	}
	if c.Err() == nil {
		s.Economy.State(c)
	}
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Military, err = military.New(s.World); err != nil {
			c.Fail("military: %v", err)
		}
	}
	if c.Err() == nil && c.Since(2) {
		s.Military.State(c)
	}
	for i := range s.seats {
		kernel.CodeInt(c, &s.seats[i])
	}
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Treaties, err = diplomacy.NewTreaties(s.World.Content()); err != nil {
			c.Fail("treaties: %v", err)
		}
	}
	if c.Err() == nil {
		s.Treaties.State(c)
	}
	s.Calendar.State(c)
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Events, err = events.New(s.World.Content()); err != nil {
			c.Fail("events: %v", err)
		}
	}
	if c.Err() == nil {
		s.Events.State(c)
	}
	if c.Since(2) {
		s.Ledger.StateFlows(c, func(id world.NationID) bool {
			_, ok := s.World.Nation(id)
			return ok
		})
	}
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Market, err = trade.New(s.World); err != nil {
			c.Fail("market: %v", err)
		}
	}
	if c.Err() == nil && c.Since(4) {
		s.Market.State(c)
	}
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Tech, err = tech.New(s.World, s.Calendar); err != nil {
			c.Fail("technology: %v", err)
		}
	}
	if c.Err() == nil && c.Since(4) {
		s.Tech.State(c)
	}
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Espionage, err = espionage.New(s.World); err != nil {
			c.Fail("espionage: %v", err)
		}
	}
	if c.Err() == nil && c.Since(5) {
		s.Economy.StateSabotage(c)
		s.Espionage.State(c)
	}
	if c.Err() == nil && c.Since(6) {
		s.Economy.StateGovernance(c)
	}
	if c.Err() == nil && c.Since(7) {
		s.Treaties.StateEmbassies(c)
		s.Military.StateSupply(c)
	}
	if c.Err() == nil && c.Since(8) {
		s.Treaties.StateContracts(c)
		s.World.StateAboard(c)
		s.World.StateOccupation(c)
		s.Military.StateSieges(c)
	}
	if c.Reading() && c.Err() == nil {
		var err error
		if s.Wars, err = diplomacy.NewWars(s.World); err != nil {
			c.Fail("wars: %v", err)
		}
		if s.Duties, err = diplomacy.NewDuties(s.World.Content()); err != nil {
			c.Fail("duties: %v", err)
		}
		if s.Conferences, err = diplomacy.NewConferences(s.World.Content()); err != nil {
			c.Fail("peace conferences: %v", err)
		}
		if s.Courts, err = diplomacy.NewCourts(s.World); err != nil {
			c.Fail("minor nations: %v", err)
		}
		if s.Congress, err = diplomacy.NewCongress(s.World.Content(), s.Calendar); err != nil {
			c.Fail("congress: %v", err)
		}
		s.Annals = new(diplomacy.Annals)
		s.Roll = new(victory.Roll)
		s.Archive = new(victory.Archive)
		if s.Board, err = newBoard(s.World.Content()); err != nil {
			c.Fail("scores: %v", err)
		}
		if s.Standing, err = orders.New(s.World); err != nil {
			c.Fail("standing orders: %v", err)
		}
	}
	if c.Err() == nil && c.Since(9) {
		s.Wars.State(c)
		s.Standing.State(c, s.World)
		s.Economy.StateRuled(c)
	}
	if c.Err() == nil && c.Since(10) {
		s.Standing.StateOffers(c)
		s.Economy.StateRuledWork(c)
	}
	if c.Err() == nil && c.Since(11) {
		s.Treaties.StatePacts(c)
		s.Duties.State(c)
		s.Military.StateRuled(c)
	}
	if c.Err() == nil && c.Since(12) {
		s.Wars.StatePoints(c)
		s.Conferences.State(c)
		s.Courts.State(c)
	}
	if c.Err() == nil && c.Since(13) {
		s.Economy.StateTaxed(c)
		s.Annals.State(c)
	}
	if c.Err() == nil && c.Since(14) {
		s.Roll.State(c)
		s.Economy.StateClosed(c)
		s.Courts.StateLands(c)
	}
	if c.Err() == nil && c.Since(15) {
		s.Congress.State(c)
	}
	if c.Err() == nil && c.Since(16) {
		s.Military.StateBlockades(c)
		s.Market.StateRaids(c)
	}
	if c.Err() == nil && c.Since(17) {
		s.Wars.StateEarned(c)
		s.Board.State(c)
	}
	if c.Err() == nil && c.Since(18) {
		s.Archive.State(c)
	}
	if c.Err() == nil && c.Since(19) {
		s.Board.StateSeasons(c)
	}
	if c.Err() == nil && c.Since(20) {
		s.Economy.StateMoves(c)
	}
	if c.Err() == nil && c.Since(5) {
		s.Military.CodeChance(c) // It stays the last thing.
	}
	if c.Reading() && c.Err() == nil {
		if err := s.Tech.Validate(s.World); err != nil { // The effects rely on it.
			c.Fail("%v", err)
			return
		}
		s.connect()
		if !c.Since(4) {
			s.Tech.Meet(s.World, s.Economy, s.Treaties)
		}
		if !c.Since(5) {
			if err := s.Military.Refresh(s.World); err != nil {
				c.Fail("%v", err)
			}
		}
		if !c.Since(6) {
			s.Military.RoutBroken(s.World)
		}
		s.check(c)
	}
}

type binaryPart interface {
	MarshalBinary() ([]byte, error)
	UnmarshalBinary(data []byte) error
}

// codeBinary codes a part that has a binary format of its own.
func codeBinary(c *kernel.Coder, name string, part binaryPart) {
	if c.Err() != nil {
		return
	}
	var data []byte
	var err error
	if !c.Reading() {
		data, err = part.MarshalBinary()
	}
	c.Bytes(&data)
	if c.Reading() && c.Err() == nil {
		err = part.UnmarshalBinary(data)
	}
	if err != nil {
		c.Fail("%s: %v", name, err)
	}
}

// check looks for references between the parts that lead nowhere.
func (s *State) check(c *kernel.Coder) {
	for _, a := range s.Ledger.Accounts() {
		if a.Kind() != economy.KindNation {
			continue
		}
		if _, ok := s.World.Nation(world.NationID(a.ID())); !ok {
			c.Fail("the ledger has an account of a missing nation")
		}
	}
	if err := s.checkSeats(); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Treaties.Check(s.Ledger, s.Relations); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Duties.Validate(s.Wars, s.Treaties); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Conferences.Validate(s.World, s.Wars); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Courts.Validate(s.World, s.Wars); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Congress.Validate(s.World, s.plays); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Annals.Validate(s.World); err != nil {
		c.Fail("%v", err)
	}
	if err := s.checkRoll(); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Board.Validate(s.World); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Archive.Validate(s.World); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Economy.Validate(s.World, s.Ledger); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Market.Validate(s.World, s.Ledger); err != nil {
		c.Fail("%v", err)
	}
	for n := range s.World.Seated() {
		for _, e := range s.Standing.Rules(n.ID) {
			if e.Offer > s.Market.Issued(n.ID) { // Otherwise the rule could get an offer that it did not post.
				c.Fail("a rule of nation %d has an offer that never was", n.ID)
			}
		}
	}
	if err := s.Military.Validate(s.World, s.Ledger); err != nil {
		c.Fail("%v", err)
	}
	if err := s.Espionage.Validate(s.World); err != nil {
		c.Fail("%v", err)
	}
}

// checkSeats checks that each nation has exactly one seat, and a minor one none.
func (s *State) checkSeats() error {
	taken := map[world.NationID]bool{} // For lookup only.
	for i, id := range s.seats {
		if id == 0 {
			continue
		}
		if !s.World.WasSeated(id) || taken[id] {
			return fmt.Errorf("%w: seat %d", ErrSeats, i+1)
		}
		taken[id] = true
	}
	for n := range s.World.Seated() {
		if !taken[n.ID] {
			return fmt.Errorf("%w: nation %d has none", ErrSeats, n.ID)
		}
	}
	return nil
}
