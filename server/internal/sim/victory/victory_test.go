package victory

import (
	"errors"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// has is a nation in good order.
func has(id world.NationID, provinces int) Standing {
	return Standing{Nation: id, Provinces: provinces, Reputation: 70}
}

func with(s Standing, change func(*Standing)) Standing {
	change(&s)
	return s
}

func resigned(s *Standing) { s.Resigned = true }
func bankrupt(s *Standing) { s.Bankrupt = true }
func annexed(s *Standing)  { s.Annexed = true }

func TestRoutes(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		standing Standing
		want     Route
	}{
		"plays on":                    {has(1, 1), None},
		"no land":                     {has(1, 0), Military},
		"bankrupt":                    {with(has(1, 1), bankrupt), Economic},
		"annexed, so without land":    {with(has(1, 0), annexed), Diplomatic},
		"resigned":                    {with(has(1, 1), resigned), Resigned},
		"resigned while bankrupt":     {with(with(has(1, 1), bankrupt), resigned), Resigned},
		"annexed after it resigned":   {with(with(has(1, 0), annexed), resigned), Diplomatic},
		"bankrupt with the last town": {with(has(1, 0), bankrupt), Economic},
	} {
		var r Roll
		falls := r.Judge(5, []Standing{tt.standing, has(2, 1), has(3, 1)})
		if tt.want == None && len(falls) != 0 || tt.want != None && !slices.Equal(falls, []Fall{{1, tt.want, 5}}) {
			t.Errorf("%s: %+v, want route %d", name, falls, tt.want)
		}
		if _, over := r.Over(); over || r.End() != 0 {
			t.Errorf("%s: over with two left", name)
		}
	}
}

func TestWhoWins(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		standings []Standing
		losers    []world.NationID
		winner    world.NationID
	}{
		"one is left":               {[]Standing{has(1, 0), has(2, 1)}, []world.NationID{1}, 2},
		"two of three lose":         {[]Standing{has(1, 0), has(2, 1), with(has(3, 1), resigned)}, []world.NationID{1, 3}, 2},
		"land counts first":         {[]Standing{has(1, 0), with(has(2, 1), resigned)}, []world.NationID{1}, 2},
		"then who did not resign":   {[]Standing{with(has(1, 9), resigned), with(has(2, 1), bankrupt)}, []world.NationID{1}, 2},
		"then the provinces":        {[]Standing{with(has(1, 2), resigned), with(has(2, 3), resigned)}, []world.NationID{1}, 2},
		"then the reputation":       {[]Standing{has(1, 0), with(has(2, 0), func(s *Standing) { s.Reputation = 71 })}, []world.NationID{1}, 2},
		"and at last the lowest ID": {[]Standing{has(1, 0), has(2, 0), has(3, 0)}, []world.NationID{2, 3}, 1},
	} {
		var r Roll
		var got []world.NationID
		for _, f := range r.Judge(9, tt.standings) {
			got = append(got, f.Nation)
		}
		winner, over := r.Over()
		if !slices.Equal(got, tt.losers) || !over || winner != tt.winner || r.End() != 9 {
			t.Errorf("%s: %v lose and %d wins, want %v and %d", name, got, winner, tt.losers, tt.winner)
		}
		if _, lost := r.Fall(tt.winner); lost {
			t.Errorf("%s: the winner has lost", name)
		}
		// Nothing that happens later changes it.
		if more := r.Judge(10, []Standing{has(tt.winner, 0)}); len(more) != 0 || r.End() != 9 || r.Len() != len(tt.losers) {
			t.Errorf("%s: went on with %+v", name, more)
		}
	}
}

// A match that began with one nation is not won by it, and one that began with two is, however they went.
func TestAlone(t *testing.T) {
	t.Parallel()
	var alone Roll
	for tick := range kernel.Tick(5) {
		alone.Judge(tick+1, []Standing{has(1, 1)})
	}
	if _, over := alone.Over(); over {
		t.Error("won without an opponent")
	}
	if falls := alone.Judge(6, []Standing{has(1, 0)}); len(falls) != 1 {
		t.Errorf("falls %+v", falls)
	}
	if winner, over := alone.Over(); !over || winner != 0 {
		t.Errorf("winner %d, %t", winner, over)
	}
	var empty Roll
	empty.Judge(1, nil)
	if _, over := empty.Over(); over {
		t.Error("a match without nations is over")
	}
}

func TestResigning(t *testing.T) {
	t.Parallel()
	var r Roll
	for _, id := range []world.NationID{3, 1, 3} {
		r.Resign(id)
	}
	if !r.Resigning(1) || r.Resigning(2) || !r.Resigning(3) || !slices.Equal(r.resigning, []world.NationID{1, 3}) {
		t.Errorf("resigning: %v", r.resigning)
	}
	r.Judge(1, []Standing{has(1, 1), has(2, 1), has(3, 1)})
	if r.Resigning(1) {
		t.Error("a resignation counts twice")
	}
}

// saved is a roll with its world, so that it can be encoded.
type saved struct{ *Roll }

func TestRollIsSaved(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	r := Roll{falls: []Fall{{2, Resigned, 4}, {1, Military, 9}}, resigning: []world.NationID{3, 4}}
	encode := func(r *Roll) []byte {
		loop, err := kernel.NewLoop([]byte("sixteen byte seed"), saved{r})
		if err != nil {
			t.Fatal(err)
		}
		data, err := kernel.EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var again Roll
	if _, err := kernel.DecodeState(encode(&r), saved{&again}); err != nil {
		t.Fatal(err)
	}
	if err := again.Validate(w); err != nil || !slices.Equal(again.Falls(), r.falls) || !again.Resigning(4) {
		t.Errorf("read %+v, %v", again, err)
	}
}

func TestValidateRefuses(t *testing.T) {
	t.Parallel()
	w := worldtest.New()
	if err := new(Roll).Validate(w); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]Roll{
		"no such nation":      {falls: []Fall{{999, Military, 1}}},
		"twice":               {falls: []Fall{{1, Military, 1}, {1, Resigned, 2}}},
		"no route":            {falls: []Fall{{1, None, 1}}},
		"unknown route":       {falls: []Fall{{1, routeCount, 1}}},
		"before the start":    {falls: []Fall{{1, Military, 0}}},
		"back in time":        {falls: []Fall{{1, Military, 5}, {2, Military, 4}}},
		"resigns from afar":   {resigning: []world.NationID{999}},
		"resigns twice":       {resigning: []world.NationID{1, 1}},
		"ends before it does": {end: -1},
		"won without an end":  {winner: 1},
		"won by nobody":       {end: 5},
		"won by a stranger":   {end: 5, winner: 999},
		"won by a loser":      {end: 5, winner: 1, falls: []Fall{{1, Military, 5}}},
	} {
		if err := r.Validate(w); !errors.Is(err, ErrRoll) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := w.Fall(1); err != nil {
		t.Fatal(err)
	}
	if err := new(Roll).Validate(w); !errors.Is(err, ErrRoll) {
		t.Errorf("a fallen nation that did not lose: %v", err)
	}
}
