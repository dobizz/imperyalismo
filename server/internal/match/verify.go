package match

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sort"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// logEvery is how many ticks a verification plays at least between two reports of its progress: 1 hour of the match.
const logEvery = kernel.Tick(kernel.Governance)

var (
	// ErrPruned reports a match whose oldest commands were removed while they were read. Verify it again.
	ErrPruned = errors.New("old commands were removed meanwhile")
	// ErrCleared reports a match that ended so long ago that its log was removed. Nobody can say any more whether it was altered.
	ErrCleared = errors.New("the match ended long ago, and its commands, hashes and snapshots were removed")
	// errOver reports a replay that came to an end that the match did not have.
	errOver = errors.New("the replayed match is over before")
	// errMisplaced reports a command that a snapshot should include, but does not.
	errMisplaced = errors.New("the log has commands for ticks at which the match did not know them yet")
)

// Archive is what a verification reads. [store.Store] implements it.
type Archive interface {
	MatchToRun(ctx context.Context, id store.MatchID) (store.MatchToRun, error)
	SnapshotBefore(ctx context.Context, id store.MatchID, tick int64) (store.Snapshot, error)
	StateHashesAfter(ctx context.Context, id store.MatchID, tick int64) ([]store.StateHash, error)
	CommandsAfter(ctx context.Context, id store.MatchID, sequence int64) ([]store.Command, error)
}

// Verdict says whether a stored match is what its command log gives.
type Verdict struct {
	// Rebuilt says that the replay began with the seed. Otherwise it began with the snapshot at From, because the commands
	// before it are gone, and nothing is known about the time before.
	Rebuilt bool
	From    kernel.Tick
	// Hashes is at how many ticks the replay gave the recorded hashes too, and Tick is the last of these.
	Hashes int
	Tick   kernel.Tick
	// Uncovered is how many commands came after the last recorded hash. Nothing is known about them.
	Uncovered int
	// Difference is nil if the replay gave all recorded hashes.
	Difference *Difference
}

// Difference is the first one between a stored match and its replay.
type Difference struct {
	// Tick is that of the recorded hash that the replay does not give, or the one at which the replay could not go on.
	Tick kernel.Tick
	// Recorded and Replayed are the hashes at that tick. Replayed is nil if the replay did not get there.
	Recorded, Replayed []byte
	// Err is nil if only the hashes differ.
	Err error
	// Suspects are the commands that can be the cause: those that had their turn after the last equal hash. The cause can
	// also be one that is missing in the log, a changed snapshot, or a program that is not the one that ran the match.
	Suspects []store.Command
}

// Verify plays a stored match again, compares its state with every recorded hash, and stops at the first difference. These are
// the hashes of the log, which come every minute, and those of the snapshots. A match from before there was a log of hashes has
// only the latter. It changes nothing, and the match may still be running. The logger gets the progress.
//
// It cannot find a change whose effect is gone at the next hash, such as in an order that a later one replaced before then.
//
// It returns ErrCleared for a match whose log was removed long after its end, ErrOtherRules for one that this program cannot
// replay, and ErrNoSnapshot for one without any snapshot.
func Verify(ctx context.Context, archive Archive, rules Rules, id store.MatchID, logger *slog.Logger) (Verdict, error) {
	m, err := archive.MatchToRun(ctx, id)
	if err != nil {
		return Verdict{}, err
	}
	// Before the rules, because no other program can replay such a match either. Its snapshots go first, see store.ClearMatch.
	if m.Status == store.StatusFinished {
		if _, err := archive.SnapshotBefore(ctx, id, math.MaxInt64); errors.Is(err, store.ErrNotFound) {
			return Verdict{}, ErrCleared
		} else if err != nil {
			return Verdict{}, err
		}
	}
	if err := rules.fit(m); err != nil {
		return Verdict{}, err
	}
	first, hashes, commands, err := record(ctx, archive, rules, id)
	if err != nil {
		return Verdict{}, err
	}
	last := slices.MaxFunc(hashes, func(a, b store.StateHash) int { return cmp.Compare(a.LastSequence, b.LastSequence) })
	covered := through(commands, last.LastSequence)
	r := replayer{logger: logger, commands: commands[:covered], verdict: Verdict{Uncovered: len(commands) - covered}}

	// The commands of a match with an end are not removed as long as it has a snapshot, so it can always start from its seed.
	if m.EndTick != 0 || first.Tick == 0 {
		r.verdict.Rebuilt = true
		if err := guard(func() error { r.game, err = rules.build(m); return err }); err != nil {
			return Verdict{}, fmt.Errorf("build the match: %w", err)
		}
	} else {
		r.verdict.From = kernel.Tick(first.Tick)
		if r.game, err = rules.open(first, 0); err != nil {
			r.verdict.Difference = &Difference{Tick: r.verdict.From, Recorded: first.Hash, Err: err}
			return r.verdict, nil
		}
		r.next = through(r.commands, int64(r.game.Last()))
	}
	for _, hash := range hashes {
		if hash.Tick < int64(r.verdict.From) {
			continue
		}
		r.verdict.Difference, err = r.reach(ctx, hash)
		if err != nil || r.verdict.Difference != nil {
			return r.verdict, err
		}
	}
	return r.verdict, nil
}

// record reads the oldest snapshot of a match, all recorded hashes and all commands, the last two from the oldest on. The
// hashes include those of the snapshots, so there is at least one.
func record(
	ctx context.Context, archive Archive, rules Rules, id store.MatchID,
) (oldest store.Snapshot, hashes []store.StateHash, commands []store.Command, err error) {
	fail := func(err error) (store.Snapshot, []store.StateHash, []store.Command, error) {
		return store.Snapshot{}, nil, nil, err
	}
	for tick := int64(math.MaxInt64); ; tick = oldest.Tick {
		snapshot, err := archive.SnapshotBefore(ctx, id, tick)
		if errors.Is(err, store.ErrNotFound) {
			break
		}
		if err != nil {
			return fail(err)
		}
		oldest = snapshot
		hashes = append(hashes, store.StateHash{
			Tick: snapshot.Tick, LastSequence: snapshot.LastSequence, RulesetVersion: snapshot.RulesetVersion, Hash: snapshot.Hash,
		})
	}
	if len(hashes) == 0 {
		return fail(ErrNoSnapshot)
	}
	logged, err := archive.StateHashesAfter(ctx, id, -1)
	if err != nil {
		return fail(err)
	}
	hashes = append(hashes, logged...)
	slices.SortStableFunc(hashes, func(a, b store.StateHash) int { return cmp.Compare(a.Tick, b.Tick) })
	for _, h := range hashes {
		if h.RulesetVersion != rules.Version {
			return fail(fmt.Errorf("%w: rules %s at tick %d", ErrOtherRules, h.RulesetVersion, h.Tick))
		}
	}
	// After the hashes, so that no command is missing that the match knew at one of them.
	commands, err = archive.CommandsAfter(ctx, id, 0)
	if err != nil {
		return fail(err)
	}
	// A snapshot goes together with the commands that it lacks.
	if again, err := archive.SnapshotBefore(ctx, id, oldest.Tick+1); errors.Is(err, store.ErrNotFound) || err == nil && again.Tick != oldest.Tick {
		return fail(ErrPruned)
	} else if err != nil {
		return fail(err)
	}
	return oldest, hashes, commands, nil
}

// through returns how many commands there are up to a sequence.
func through(commands []store.Command, sequence int64) int {
	return sort.Search(len(commands), func(i int) bool { return commands[i].Sequence > sequence })
}

// replayer plays a match again.
type replayer struct {
	logger   *slog.Logger
	game     Game
	commands []store.Command // Those that the match knew at some recorded hash.
	next     int             // The first that the game does not have.
	logged   kernel.Tick     // When the logger last heard of the progress.
	verdict  Verdict
}

// reach plays up to a recorded hash and compares it.
func (r *replayer) reach(ctx context.Context, recorded store.StateHash) (*Difference, error) {
	// A hash that was recorded while a recovery replayed the log knows of more commands than those after it.
	known := max(through(r.commands, recorded.LastSequence), r.next)
	differs := func(tick kernel.Tick, replayed []byte, err error) *Difference {
		d := &Difference{Tick: tick, Recorded: recorded.Hash, Replayed: replayed, Err: err}
		for _, c := range r.commands[:known] {
			if r.verdict.Hashes == 0 || c.Tick > int64(r.verdict.Tick) {
				d.Suspects = append(d.Suspects, c)
			}
		}
		return d
	}
	at := kernel.Tick(recorded.Tick)
	if failed, err := r.play(ctx, at, known); err != nil {
		return nil, err
	} else if failed != nil {
		return differs(r.game.Tick()+1, nil, failed), nil
	}
	if r.game.Tick() != at {
		return differs(at, nil, fmt.Errorf("%w, at tick %d", errOver, r.game.Tick())), nil
	}
	hash, err := r.game.Hash()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(hash[:], recorded.Hash) {
		return differs(at, hash[:], nil), nil
	}
	// The match placed each command after the last tick that had run, so it knew all of earlier ticks.
	var misplaced []store.Command
	for _, c := range r.commands[known:] {
		if c.Tick <= recorded.Tick {
			misplaced = append(misplaced, c)
		}
	}
	if len(misplaced) > 0 {
		return &Difference{Tick: at, Recorded: recorded.Hash, Replayed: hash[:], Err: errMisplaced, Suspects: misplaced}, nil
	}
	if r.verdict.Hashes == 0 || at > r.verdict.Tick { // A snapshot and the log can have the same tick.
		r.verdict.Hashes++
	}
	r.verdict.Tick = at
	if at == 0 || at >= r.logged+logEvery {
		r.logged = at
		r.logger.Info("hashes confirmed", "tick", at, "hashes", r.verdict.Hashes)
	}
	return nil, nil
}

// play brings the game to a tick, unless the match is over before. It uses the commands before known. The first error says
// why the game cannot go on, and the second one why the verification cannot.
func (r *replayer) play(ctx context.Context, to kernel.Tick, known int) (failed, err error) {
	// The game gets each command only shortly before its turn, because many that wait make it slow. It needs them in the order
	// of their sequence, which is nearly that of their ticks. soonest[i] is the first tick of the commands from r.next+i on.
	from := r.next
	soonest := make([]int64, known-from)
	for i := len(soonest) - 1; i >= 0; i-- {
		soonest[i] = r.commands[from+i].Tick
		if i+1 < len(soonest) {
			soonest[i] = min(soonest[i], soonest[i+1])
		}
	}
	for r.game.Tick() < to {
		if _, over := r.game.Over(); over {
			return nil, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for ; r.next < known && soonest[r.next-from] <= int64(r.game.Tick())+1; r.next++ {
			if err := r.game.Enqueue(logged(r.commands[r.next])); err != nil {
				return err, nil
			}
		}
		if err := guard(r.game.Step); err != nil {
			return err, nil
		}
	}
	return nil, nil
}
