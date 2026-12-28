// Package simulate runs many matches of bots at full speed, several side by side. It is for tools and for tests that
// need numbers from many matches. Each match is a [trial.Trial], so it does not depend on the others or on how many run
// at a time.
package simulate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// TicksPerDay is how many ticks a day of real time has.
const TicksPerDay = 24 * kernel.Tick(kernel.Governance)

// ErrOptions reports options that no match can be made from. The text says which one is wrong.
var ErrOptions = errors.New("invalid options")

// Seat says who plays in a seat.
type Seat struct {
	// Nation is a key, or empty for one that the seed of the match draws from those that nobody else has.
	Nation string
	// Level is easy, medium, hard or insane.
	Level string
	// Brain is the planner if it is nil.
	Brain bots.New
	// Neutral makes the planner play without the leaning of its nation.
	Neutral bool
	// Uncontrolled plays with [planner.Uncontrolled] and not with the planner.
	Uncontrolled bool
}

// Options describe matches that differ only in their seed.
type Options struct {
	Content *content.Set
	// Seed is the number of the first match. The others count up from it.
	Seed    uint64
	Matches int
	// Days is the length, which sets the pace of the calendar: 7, 14 or 30.
	Days int64
	// EndTick makes the matches end before that, at the same pace. 0 is the whole length.
	EndTick kernel.Tick
	Seats   []Seat
	// InTurn has levels. The first match has the first one for all seats, the next one the second, and so on, whatever Seats says.
	InTurn []string
	// Mirrored plays each seed twice in a row, the second time with the levels, brains and leanings of each two neighbouring seats
	// swapped. The nations stay, so that both sides get all of them. Matches and Seats must be even.
	Mirrored bool
	// Parallel is how many matches run at a time.
	Parallel int
	// Results keeps each match as soon as it is over, and has those that are not played again. It is from [OpenResults] with the
	// same options, or nil.
	Results *Results
	// Watch is called after each match, never twice at a time, in the order in which they are over, but not for those that Results had. It may
	// be nil.
	Watch func(Match)
}

// Match is a match that is over. In JSON it is the same whenever and wherever it is played.
type Match struct {
	Seed uint64 `json:"seed"`
	// Mirrored marks the second match with a seed, see [Options].
	Mirrored bool `json:"mirrored,omitempty"`
	// Neutral has the nations that played without their leaning.
	Neutral []string `json:"neutral,omitempty"`
	// Uncontrolled has the nations that expanded without control.
	Uncontrolled []string    `json:"uncontrolled,omitempty"`
	Days         int64       `json:"days"`
	EndTick      kernel.Tick `json:"end_tick"`
	trial.Report
	// Took is how long it took to work out.
	Took time.Duration `json:"-"`
}

// Run plays all matches and returns them in the order of their seeds. If one fails or ctx ends, it stops the others and
// returns those that were over by then, with the error.
func Run(ctx context.Context, o Options) ([]Match, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	matches := make([]*Match, o.Matches)
	if o.Results != nil {
		for i, m := range o.Results.done { // Each has its own place.
			matches[i] = &m
		}
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	next := make(chan int)
	var mu sync.Mutex
	finish := func(i int, m Match) error {
		mu.Lock()
		defer mu.Unlock()
		matches[i] = &m
		if o.Results != nil {
			if err := o.Results.add(i, m); err != nil {
				return err
			}
		}
		if o.Watch != nil {
			o.Watch(m)
		}
		return nil
	}
	var workers sync.WaitGroup
	for range min(o.Parallel, o.Matches) {
		workers.Go(func() {
			for i := range next {
				m, err := o.play(ctx, i)
				if err != nil {
					stop(fmt.Errorf("the match with seed %d: %w", m.Seed, err))
					return
				}
				if err := finish(i, m); err != nil {
					stop(fmt.Errorf("keep the match with seed %d: %w", m.Seed, err))
					return
				}
			}
		})
	}
deal:
	for i := range matches {
		if o.Results != nil {
			if _, done := o.Results.done[i]; done {
				continue
			}
		}
		select {
		case next <- i:
		case <-ctx.Done():
			break deal
		}
	}
	close(next)
	workers.Wait()
	list := make([]Match, 0, len(matches))
	for _, m := range matches {
		if m != nil {
			list = append(list, *m)
		}
	}
	if len(list) < len(matches) {
		return list, context.Cause(ctx)
	}
	return list, nil
}

// play plays the match with a number from 0.
func (o *Options) play(ctx context.Context, i int) (Match, error) {
	began := time.Now()
	seed, mirrored := o.number(i)
	m := Match{Seed: seed, Mirrored: mirrored, Days: o.Days, EndTick: o.end()}
	secret := fmt.Appendf(nil, "simulated match %020d", seed)
	drawn, err := o.draw(secret)
	if err != nil {
		return m, err
	}
	if mirrored {
		for i := 0; i < len(drawn); i += 2 {
			a, b := &drawn[i], &drawn[i+1]
			a.Nation, b.Nation = b.Nation, a.Nation
			*a, *b = *b, *a
		}
	}
	if len(o.InTurn) > 0 {
		for at := range drawn {
			drawn[at].Level = o.InTurn[(seed-o.Seed)%uint64(len(o.InTurn))]
		}
	}
	seats := make([]trial.Seat, len(drawn))
	for i, s := range drawn {
		seats[i] = trial.Seat{Nation: s.Nation, Level: s.Level, Brain: s.Brain}
		switch {
		case s.Uncontrolled:
			seats[i].Brain = planner.Uncontrolled
			m.Uncontrolled = append(m.Uncontrolled, s.Nation)
		case s.Brain == nil && s.Neutral:
			seats[i].Brain = planner.Neutral
			m.Neutral = append(m.Neutral, s.Nation)
		case s.Brain == nil:
			seats[i].Brain = planner.New
		}
	}
	t, err := trial.New(trial.Config{Content: o.Content, Seed: secret, Seats: seats, Days: o.Days, EndTick: m.EndTick})
	if err != nil {
		return m, err
	}
	if err := t.Play(ctx); err != nil {
		return m, err
	}
	m.Report, err = t.Report()
	m.Took = time.Since(began)
	return m, err
}

// number returns the seed of the match with a number, and whether it is the second one with it.
func (o *Options) number(i int) (seed uint64, mirrored bool) {
	if o.Mirrored {
		i, mirrored = i/2, i%2 == 1
	}
	return o.Seed + uint64(i), mirrored //nolint:gosec // Not negative.
}

func (o *Options) end() kernel.Tick {
	if o.EndTick != 0 {
		return o.EndTick
	}
	return kernel.Tick(o.Days) * TicksPerDay
}

// draw returns the seats of a match, with a nation in each.
func (o *Options) draw(seed []byte) ([]Seat, error) {
	random, err := kernel.NewStream(seed, "nations of the seats")
	if err != nil {
		return nil, err
	}
	free := slices.DeleteFunc(Nations(o.Content), func(nation string) bool {
		return slices.ContainsFunc(o.Seats, func(s Seat) bool { return s.Nation == nation })
	})
	seats := slices.Clone(o.Seats)
	for i, s := range seats {
		if s.Nation == "" {
			at, err := random.Int64N(int64(len(free)))
			if err != nil {
				return nil, err
			}
			seats[i].Nation = free[at]
			free = slices.Delete(free, int(at), int(at)+1)
		}
	}
	return seats, nil
}

// Nations returns the keys of the nations that can have a seat, sorted.
func Nations(set *content.Set) (list []string) {
	for key, n := range set.Playable() {
		if len(n.Provinces) > 0 {
			list = append(list, key)
		}
	}
	return list
}

func (o *Options) check() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrOptions}, args...)...)
	}
	nations := Nations(o.Content)
	switch {
	case o.Matches < 1:
		return bad("%d matches, at least 1 is needed", o.Matches)
	case o.Seed+uint64(o.Matches-1) < o.Seed: //nolint:gosec // Not negative.
		return bad("the seeds from %d on do not suffice for %d matches", o.Seed, o.Matches)
	case o.Mirrored && (o.Matches%2 != 0 || len(o.Seats)%2 != 0):
		return bad("%d mirrored matches with %d seats, both must be even", o.Matches, len(o.Seats))
	case o.Parallel < 1:
		return bad("%d matches at a time, at least 1 is needed", o.Parallel)
	case !slices.Contains([]int64{7, 14, 30}, o.Days):
		return bad("a length of %d days, it can be 7, 14 or 30", o.Days)
	case o.EndTick < 0 || o.EndTick > kernel.Tick(o.Days)*TicksPerDay:
		return bad("an end at tick %d of a match of %d days", o.EndTick, o.Days)
	case len(o.Seats) < 1 || len(o.Seats) > min(kernel.MaxSeats, len(nations)):
		return bad("%d seats, there can be from 1 to %d", len(o.Seats), min(kernel.MaxSeats, len(nations)))
	}
	for _, level := range o.InTurn {
		if !slices.Contains(bots.Levels, level) {
			return bad("no level %q, there are %v", level, bots.Levels)
		}
	}
	taken := map[string]bool{"": false}
	for _, s := range o.Seats {
		switch {
		case !slices.Contains(bots.Levels, s.Level):
			return bad("no level %q, there are %v", s.Level, bots.Levels)
		case s.Nation != "" && !slices.Contains(nations, s.Nation):
			return bad("no nation %q, there are %v", s.Nation, nations)
		case taken[s.Nation]:
			return bad("nation %q has two seats", s.Nation)
		}
		taken[s.Nation] = s.Nation != ""
	}
	return nil
}
