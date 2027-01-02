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
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/sim/victory"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

var (
	// ErrOtherRules reports a match that was started with other rules or game data than this program has.
	// To go on would give another result than the same match anywhere else.
	ErrOtherRules = errors.New("the match belongs to other rules or game data")
	// ErrNoSnapshot reports a running match without a snapshot that can be used.
	ErrNoSnapshot = errors.New("no usable snapshot")
	// errStorage marks errors of the database, which may be gone at the next attempt.
	errStorage = errors.New("storage")
)

// Game is a whole match with its rules, such as state.Match.
type Game interface {
	Simulation
	Commands
	// Enqueue adds a command from the log.
	Enqueue(command kernel.Command) error
	// Last returns the newest command that the game has taken.
	Last() kernel.Sequence
	Hash() (kernel.Hash, error)
	// Audit returns what does not add up in the goods, the money and the debts, or nothing. It is secret.
	Audit() []economy.Discrepancy
	// Sales returns the trades of the last economy tick between nations that have a seat. It is secret.
	Sales() []trade.SeatSale
	// Feed returns the start of a feed with what a seat may see, and whether the seat has a nation.
	Feed(seat kernel.Seat) (*vision.Feed, bool)
	// Journal returns a copy of what a seat may read about the last days, and whether the seat has a nation.
	Journal(seat kernel.Seat) ([]vision.Entry, bool)
	// Capture copies the game quickly. pack makes a snapshot of the copy, in any goroutine.
	Capture() (pack func() ([]byte, error), err error)
	// Fall returns how the nation of a seat has lost the game, and whether it has.
	Fall(seat kernel.Seat) (victory.Fall, bool)
	// Over returns how the match ended, and whether it did. Then no more steps are needed.
	Over() (victory.End, bool)
	// Results returns what is written down about a match that is over. It is secret before.
	Results() (victory.Results, error)
	// PreviewOrders copies the game quickly. run says what the standing orders of a seat would do now, in any
	// goroutine. ok is false for a seat without a nation.
	PreviewOrders(seat kernel.Seat, request *pb.PreviewOrders) (run func() (*pb.OrdersPreview, error), ok bool, err error)
	// Try copies the game quickly. run says what would become of a command from a seat now, in any goroutine. ok is false for
	// a seat without a nation.
	Try(seat kernel.Seat, payload []byte) (run func() (kernel.Result, error), ok bool, err error)
	// Cedes says whether a command of a seat would give away the land of its nation or put it under another one. unsure means
	// that nobody can say it yet.
	Cedes(seat kernel.Seat, payload []byte) (gives, unsure bool)
}

// Setup is what a new game depends on besides the rules and the game data.
type Setup struct {
	// Seed is secret.
	Seed []byte
	// Seats holds the key of the nation of each seat.
	Seats map[kernel.Seat]string
	// Days is how long the match lasts in days of real time, or 0 if it has no end.
	Days int64
	// EndTick is the last tick of the match, or 0 if it has no end.
	EndTick kernel.Tick
}

// Rules builds games.
type Rules struct {
	// Version and ContentHash identify the rules and the game data.
	Version     string
	ContentHash []byte
	// New returns a game at tick 0.
	New func(setup Setup) (Game, error)
	// Restore returns the game from a snapshot. The last tick is not in there, and is the one that New got.
	Restore func(snapshot []byte, endTick kernel.Tick) (Game, error)
}

// id returns what a match must have begun with to run here.
func (r Rules) id() store.Ruleset {
	return store.Ruleset{Version: r.Version, ContentHash: r.ContentHash}
}

// fits reports whether a match that needs some rules can run here.
func (r Rules) fits(needs store.Ruleset) bool {
	return needs.Version == r.Version && bytes.Equal(needs.ContentHash, r.ContentHash)
}

// fit returns ErrOtherRules if a match was started with other rules or game data.
func (r Rules) fit(m store.MatchToRun) error {
	if !r.fits(store.Ruleset{Version: m.RulesetVersion, ContentHash: m.ContentHash}) {
		return fmt.Errorf("%w: rules %s with content %x, this program has %s with %x",
			ErrOtherRules, m.RulesetVersion, m.ContentHash, r.Version, r.ContentHash)
	}
	return nil
}

// build returns a stored match at tick 0.
func (r Rules) build(m store.MatchToRun) (Game, error) {
	seats := map[kernel.Seat]string{}
	for _, s := range m.Seats {
		seats[kernel.Seat(s.No)] = s.Nation //nolint:gosec // The database allows 1 to 16.
	}
	return r.New(Setup{Seed: m.Seed, Seats: seats, Days: int64(m.DurationDays), EndTick: kernel.Tick(m.EndTick)})
}

// Store is where matches are kept. [store.Store] implements it.
type Store interface {
	ClaimMatches(ctx context.Context, owner string, rules store.Ruleset, lasts time.Duration, except []store.MatchID) ([]store.Lease, error)
	MarkUnfit(ctx context.Context, rules store.Ruleset) error
	SuspendedMatches(ctx context.Context) ([]store.SuspendedMatch, error)
	RenewLease(ctx context.Context, lease store.Lease, lasts time.Duration, tick int64) error
	ReleaseLease(ctx context.Context, lease store.Lease) error
	Match(ctx context.Context, id store.MatchID) (store.Match, error)
	LastVisits(ctx context.Context, id store.MatchID) (map[int]int64, error)
	LastAgentCommands(ctx context.Context, id store.MatchID) (map[int]int64, error)
	MatchToRun(ctx context.Context, id store.MatchID) (store.MatchToRun, error)
	SnapshotBefore(ctx context.Context, id store.MatchID, tick int64) (store.Snapshot, error)
	CommandsAfter(ctx context.Context, id store.MatchID, sequence int64) ([]store.Command, error)
	BeginMatch(ctx context.Context, lease store.Lease, first store.Snapshot) error
	SaveSnapshot(ctx context.Context, lease store.Lease, snapshot store.Snapshot) error
	SaveStateHashes(ctx context.Context, lease store.Lease, hashes []store.StateHash) (differ []int64, err error)
	StateHashesAfter(ctx context.Context, id store.MatchID, tick int64) ([]store.StateHash, error)
	SaveEliminations(ctx context.Context, lease store.Lease, list []store.Elimination) error
	FinishMatch(ctx context.Context, lease store.Lease, results store.Results) error
	SaveCommands(ctx context.Context, lease store.Lease, commands []store.Command) ([]int64, error)
	PauseMatch(ctx context.Context, lease store.Lease, pause store.Pause) error
	PruneCommands(ctx context.Context, lease store.Lease) (removed int, err error)
	ExpiredMatches(ctx context.Context) ([]store.MatchID, error)
	ClearMatch(ctx context.Context, id store.MatchID) (store.Cleared, error)
	PruneAgentCalls(ctx context.Context) (int, error)
}

// recovery brings one match back to where it was.
type recovery struct {
	store  Store
	rules  Rules
	logger *slog.Logger
	lease  store.Lease
	// hashEvery is the same as HashEvery in Config, but must not be 0.
	hashEvery kernel.Tick
}

// game returns the match, ready to run, with an audit of every economy tick, also of those that it runs again. A match that
// has not run before is built and stored first.
func (r recovery) game(ctx context.Context) (Game, error) {
	m, err := r.store.MatchToRun(ctx, r.lease.Match)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errStorage, err)
	}
	if err := r.rules.fit(m); err != nil {
		return nil, err
	}
	if m.Status == store.StatusStarting {
		game, err := r.begin(ctx, m)
		if err != nil {
			return nil, err
		}
		return audited(game), nil
	}
	restored, err := r.restore(ctx, kernel.Tick(m.EndTick))
	if err != nil {
		return nil, err
	}
	game := audited(restored)
	from := game.Tick()
	if err := r.replay(ctx, game, kernel.Tick(m.CurrentTick)); err != nil {
		return nil, err
	}
	r.logger.Info("match recovered", "snapshot_tick", from, "tick", game.Tick())
	return game, nil
}

func (r recovery) begin(ctx context.Context, m store.MatchToRun) (Game, error) {
	game, err := r.rules.build(m)
	if err != nil {
		return nil, err
	}
	first, err := r.capture(game)
	if err != nil {
		return nil, err
	}
	snapshot, err := first()
	if err != nil {
		return nil, err
	}
	if err := r.store.BeginMatch(ctx, r.lease, snapshot); err != nil {
		return nil, fmt.Errorf("%w: %w", errStorage, err)
	}
	return game, nil
}

// capture copies a game. The function that it returns makes the snapshot.
func (r recovery) capture(game Game) (func() (store.Snapshot, error), error) {
	hash, err := r.hash(game)
	if err != nil {
		return nil, err
	}
	pack, err := game.Capture()
	if err != nil {
		return nil, err
	}
	snapshot := store.Snapshot{Tick: hash.Tick, LastSequence: hash.LastSequence, RulesetVersion: hash.RulesetVersion, Hash: hash.Hash}
	return func() (store.Snapshot, error) {
		var err error
		snapshot.State, err = pack()
		return snapshot, err
	}, nil
}

// hash returns the hash of a game after its last tick, as it is stored.
func (r recovery) hash(game Game) (store.StateHash, error) {
	hash, err := game.Hash()
	return store.StateHash{
		Tick: int64(game.Tick()), LastSequence: int64(game.Last()), RulesetVersion: r.rules.Version, Hash: hash[:],
	}, err
}

// saveHashes stores hashes. If a tick has another one already, the match is not the one that ran before: its log was changed,
// or the program does not play it in the same way. Then the first hash stays, as the evidence for [Verify], and the match
// goes on. To stop it would take the game from all players, and it could never start again.
func (r recovery) saveHashes(ctx context.Context, hashes []store.StateHash) error {
	differ, err := r.store.SaveStateHashes(ctx, r.lease, hashes)
	if len(differ) > 0 {
		r.logger.Error("the match is not the one whose hashes were recorded, verify it",
			"first_tick", differ[0], "last_tick", differ[len(differ)-1], "hashes", len(differ))
	}
	return err
}

// restore returns the game from the newest snapshot that can be used.
func (r recovery) restore(ctx context.Context, endTick kernel.Tick) (Game, error) {
	tick := int64(math.MaxInt64)
	for {
		snapshot, err := r.store.SnapshotBefore(ctx, r.lease.Match, tick)
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNoSnapshot
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errStorage, err)
		}
		game, err := r.rules.open(snapshot, endTick)
		if err == nil {
			return game, nil
		}
		tick = snapshot.Tick
		r.logger.Error("snapshot cannot be used", "snapshot_tick", tick, "error", err)
	}
}

// open returns the game from a snapshot, if its state is the one that was recorded.
func (r Rules) open(snapshot store.Snapshot, endTick kernel.Tick) (game Game, err error) {
	if snapshot.RulesetVersion != r.Version {
		return nil, fmt.Errorf("%w: rules %s", ErrOtherRules, snapshot.RulesetVersion)
	}
	if err := guard(func() error { game, err = r.Restore(snapshot.State, endTick); return err }); err != nil {
		return nil, err
	}
	hash, err := game.Hash()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(hash[:], snapshot.Hash) || int64(game.Tick()) != snapshot.Tick || int64(game.Last()) != snapshot.LastSequence {
		return nil, fmt.Errorf("%w: it holds tick %d and command %d with hash %s, not what was recorded",
			ErrNoSnapshot, game.Tick(), game.Last(), hash)
	}
	return game, nil
}

// replay gives the game the rest of the log and brings it to the last tick that is known to have run.
func (r recovery) replay(ctx context.Context, game Game, reached kernel.Tick) error {
	commands, err := r.store.CommandsAfter(ctx, r.lease.Match, int64(game.Last()))
	if err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	hashes, err := r.store.StateHashesAfter(ctx, r.lease.Match, int64(game.Tick()))
	if err != nil {
		return fmt.Errorf("%w: %w", errStorage, err)
	}
	late := postpone(commands, hashes, int64(game.Tick()))
	if len(late) > 0 {
		saved, err := r.store.SaveCommands(ctx, r.lease, late)
		if err != nil {
			return fmt.Errorf("%w: %w", errStorage, err)
		}
		if len(saved) != len(late) {
			return fmt.Errorf("%w: only %d of %d late commands were moved", errStorage, len(saved), len(late))
		}
	}
	for _, c := range commands {
		if err := game.Enqueue(logged(c)); err != nil {
			return fmt.Errorf("replay: %w", err)
		}
		reached = max(reached, kernel.Tick(c.Tick))
	}
	var replayed []store.StateHash
	for game.Tick() < reached {
		if _, over := game.Over(); over { // Commands that came too late to run.
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := game.Step(); err != nil {
			return fmt.Errorf("replay: %w", err)
		}
		if game.Tick()%r.hashEvery == 0 {
			hash, err := r.hash(game)
			if err != nil {
				return fmt.Errorf("replay: %w", err)
			}
			replayed = append(replayed, hash)
		}
	}
	if len(replayed) == 0 {
		return nil
	}
	// The match before may have ended before it stored all of them.
	if err := r.saveHashes(ctx, replayed); errors.Is(err, store.ErrLeaseLost) {
		return err
	} else if err != nil { // The match does not need them.
		r.logger.Error("state hashes not saved", "hashes", len(replayed), "error", err)
	}
	return nil
}

// postpone gives a later tick to the commands whose tick the match had passed without them, because they were stored too late
// and the server ended before it could move them. A snapshot at the tick ran, or a hash recorded after it, shows how far the
// match came without a command. It returns the commands that it changed.
func postpone(commands []store.Command, hashes []store.StateHash, ran int64) (late []store.Command) {
	slices.SortFunc(hashes, func(a, b store.StateHash) int { return cmp.Compare(a.LastSequence, b.LastSequence) })
	for i := range commands { // In the order of their sequence too.
		c := &commands[i]
		for ; len(hashes) > 0 && hashes[0].LastSequence < c.Sequence; hashes = hashes[1:] {
			ran = max(ran, hashes[0].Tick)
		}
		if c.Tick <= ran {
			c.Tick = ran + int64(kernel.MinDelay)
			late = append(late, *c)
		}
	}
	return late
}

// logged returns a command from the log as the game takes it.
func logged(c store.Command) kernel.Command {
	return kernel.Command{
		Tick: kernel.Tick(c.Tick), Sequence: kernel.Sequence(c.Sequence),
		Seat: kernel.Seat(c.Seat), ID: kernel.CommandID(c.ID), Payload: c.Payload, //nolint:gosec // The database allows 1 to 16.
	}
}
