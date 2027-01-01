package vision

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
)

// Eliminations says which nations have lost the game. That and when is public. How is not: nobody is told of a
// bankruptcy or a resignation.
type Eliminations interface {
	// Falls returns them in the order in which they lost. None ever goes.
	Falls() []victory.Fall
	// Len returns how many there are.
	Len() int
}

// readEliminations adds the nations that have lost since the last time. All views share the list.
func (v *Vision) readEliminations() {
	if v.books.Eliminations == nil || v.books.Eliminations.Len() == len(v.eliminated) {
		return
	}
	for _, f := range v.books.Eliminations.Falls()[len(v.eliminated):] {
		v.eliminated = append(v.eliminated, &pb.EliminatedNation{
			Nation: v.nationKey(f.Nation), Tick: uint32(f.Tick), //nolint:gosec // Ticks have 32 bits for 27 years.
		})
	}
}

// dropFallen ends the view and the journal of the nations that have become minor ones. They still see, because their
// garrisons fight by it.
func (v *Vision) dropFallen() {
	for n := range v.world.Minors() {
		s := v.nations[n.ID]
		if s.minor {
			continue
		}
		s.minor, s.journal, s.read, s.tallies = true, nil, pages{}, nil
		s.economy, s.market, s.technology, s.espionage, s.standing = nil, nil, nil, nil, nil
		s.embassies, s.contracts, s.sieges, s.occupations = nil, nil, nil, nil
		s.warfare, s.obligations, s.relations, s.treaties, s.peace, s.minors, s.reach = nil, nil, nil, nil, nil, nil, nil
		s.congress, s.claims, s.blockades, s.strikes = nil, nil, nil, nil
	}
}
