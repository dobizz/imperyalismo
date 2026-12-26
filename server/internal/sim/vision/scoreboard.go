package vision

import (
	"cmp"
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
)

// Scoreboard says how the nations did some hours ago, in bands, and in which order they were when a season ended. The exact
// scores are secret, those of a nation from itself too.
type Scoreboard interface {
	// Shown returns what everybody may see at a tick, and whether there is anything yet.
	Shown(tick kernel.Tick) (victory.Sample, bool)
	// Seasons returns the seasons that everybody may see at a tick, the oldest first. It grows only in a tick in which Shown
	// has a new sample.
	Seasons(tick kernel.Tick) []victory.Season
}

// scoreBands has the bands as the protocol says them.
var scoreBands = map[victory.Band]pb.ScoreBand{
	victory.Trailing: pb.ScoreBand_SCORE_BAND_TRAILING,
	victory.Weak:     pb.ScoreBand_SCORE_BAND_WEAK,
	victory.Average:  pb.ScoreBand_SCORE_BAND_AVERAGE,
	victory.Strong:   pb.ScoreBand_SCORE_BAND_STRONG,
	victory.Leading:  pb.ScoreBand_SCORE_BAND_LEADING,
}

// readScoreboard makes the part about the scores, if there are newer ones to show or a nation has lost since. All views
// share it. Nations that have lost are left out, and minor ones never were in it. Call it after readEliminations.
func (v *Vision) readScoreboard() {
	if v.books.Scoreboard == nil {
		return
	}
	sample, ok := v.books.Scoreboard.Shown(v.tick)
	tick := uint32(sample.Tick) //nolint:gosec // Ticks have 32 bits for 27 years.
	if !ok || v.scoreboard.GetTick() == tick && v.scoreboardFalls == len(v.eliminated) {
		return
	}
	v.scoreboardFalls = len(v.eliminated)
	lost := func(key string) bool {
		return slices.ContainsFunc(v.eliminated, func(e *pb.EliminatedNation) bool { return e.GetNation() == key })
	}
	now := &pb.Scoreboard{Tick: tick}
	for _, b := range sample.Nations {
		key := v.nationKey(b.Nation)
		if lost(key) {
			continue
		}
		now.Nations = append(now.Nations, &pb.NationBands{
			Nation: key, Economy: scoreBands[b.Economy], Diplomacy: scoreBands[b.Diplomacy], Military: scoreBands[b.Military],
		})
	}
	slices.SortFunc(now.Nations, func(a, b *pb.NationBands) int { return cmp.Compare(a.GetNation(), b.GetNation()) })
	for _, s := range v.books.Scoreboard.Seasons(v.tick) {
		season := &pb.Season{Number: uint32(s.Number), Tick: uint32(s.Tick)} //nolint:gosec // As above.
		for i, nation := range s.Order {
			if key := v.nationKey(nation); !lost(key) {
				season.Places = append(season.Places, &pb.SeasonPlace{Place: uint32(i + 1), Nation: key}) //nolint:gosec // At most 16.
			}
		}
		now.Seasons = append(now.Seasons, season)
	}
	v.scoreboard = now
}
