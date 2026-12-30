package trial

import (
	"context"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
)

// Report is all that is told about a match. It says nothing of how long the match took to work out, so the same Config
// always gives the same report.
type Report struct {
	Seats []SeatReport `json:"seats"`
	// EndedBy is "time", "last_nation" or "nobody", as in the lobby API, or empty while the match goes on.
	EndedBy string `json:"ended_by"`
	// Tick is the last one that ran.
	Tick kernel.Tick `json:"tick"`
	// Winner is the key of a nation, or empty if nobody won.
	Winner string `json:"winner"`
	// Ranking has the best nation first.
	Ranking []Rank `json:"ranking"`
	// Losses are in the order of the seats.
	Losses []Loss `json:"losses"`
	// Hash is that of the whole match after the last tick.
	Hash string `json:"hash"`
}

// SeatReport is a seat with what became of its orders.
type SeatReport struct {
	Seat    kernel.Seat `json:"seat"`
	Nation  string      `json:"nation"`
	Level   string      `json:"level"`
	Orders  Orders      `json:"orders"`
	Choices Choices     `json:"choices"`
	Growth  Growth      `json:"growth"`
}

// Rank is the place of a nation and its exact scores, which are 0 for one that has lost. See "Results" in
// docs/design/gameplay.md.
type Rank struct {
	Rank      int         `json:"rank"`
	Seat      kernel.Seat `json:"seat"`
	Nation    string      `json:"nation"`
	Level     string      `json:"level"`
	Economy   int64       `json:"economy"`
	Diplomacy int64       `json:"diplomacy"`
	Military  int64       `json:"military"`
	Total     int64       `json:"total"`
	// Measures is what the scores were worked out from, or nil for a nation that has lost.
	Measures *Measures `json:"measures,omitempty"`
}

// Measures is what a nation is scored by, in the units of [victory.Measures]. With it other rules for the score can be tried on
// matches that are over, because bots do not look at their score.
type Measures struct {
	Start        int64 `json:"start"`
	NetWorth     int64 `json:"net_worth"`
	Income       int64 `json:"income"`
	FoodSecurity int64 `json:"food_security"`
	LuxurySupply int64 `json:"luxury_supply"`
	Reputation   int64 `json:"reputation"`
	Treaties     int64 `json:"treaties"`
	Vassals      int64 `json:"vassals"`
	Congress     int64 `json:"congress"`
	Strength     int64 `json:"strength"`
	War          int64 `json:"war"`
	Borders      int64 `json:"borders"`
}

// Loss is how a nation lost.
type Loss struct {
	Seat   kernel.Seat `json:"seat"`
	Nation string      `json:"nation"`
	// Route is "military", "economic", "diplomatic" or "resigned".
	Route string      `json:"route"`
	Tick  kernel.Tick `json:"tick"`
}

var routes = map[victory.Route]string{
	victory.Military: "military", victory.Economic: "economic", victory.Diplomatic: "diplomatic", victory.Resigned: "resigned",
}

// Play steps until the match is over or ctx ends, whose error it returns then. A match without an end tick may never
// be over.
func (t *Trial) Play(ctx context.Context) error {
	for {
		if _, over := t.Over(); over {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := t.Step(); err != nil {
			return err
		}
	}
}

// Report returns how the match stands, or how it ended.
func (t *Trial) Report() (Report, error) {
	results, err := t.Results()
	if err != nil {
		return Report{}, err
	}
	hash, err := t.Hash()
	if err != nil {
		return Report{}, err
	}
	r := Report{Tick: t.Tick(), Hash: hash.String(), Losses: []Loss{}}
	if end, over := t.Over(); over {
		r.Winner = end.Nation
		switch {
		case end.TimeUp:
			r.EndedBy = "time"
		case end.Winner != 0:
			r.EndedBy = "last_nation"
		default:
			r.EndedBy = "nobody"
		}
	}
	for i, s := range t.seats {
		r.Seats = append(r.Seats, SeatReport{number(i), s.nation, s.level, s.orders, s.choices, s.growth})
		if fall, lost := t.Fall(number(i)); lost {
			r.Losses = append(r.Losses, Loss{number(i), s.nation, routes[fall.Route], fall.Tick})
		}
	}
	list, err := t.State().Measures()
	if err != nil {
		return Report{}, err
	}
	measures := map[string]*Measures{}
	for _, m := range list {
		nation, _ := t.State().World.Nation(m.Nation)
		measures[nation.Key] = &Measures{
			Start: m.Start, NetWorth: m.NetWorth, Income: m.Income, FoodSecurity: m.FoodSecurity, LuxurySupply: m.LuxurySupply,
			Reputation: m.Reputation, Treaties: m.Treaties, Vassals: m.Vassals, Congress: m.Congress,
			Strength: m.Strength, War: m.War, Borders: m.Borders,
		}
	}
	for _, x := range results.Ranking {
		s := t.seats[x.Seat-1]
		r.Ranking = append(r.Ranking, Rank{
			Rank: x.Rank, Seat: x.Seat, Nation: s.nation, Level: s.level,
			Economy: x.Economy, Diplomacy: x.Diplomacy, Military: x.Military, Total: x.Economy + x.Diplomacy + x.Military,
			Measures: measures[s.nation],
		})
	}
	return r, nil
}
