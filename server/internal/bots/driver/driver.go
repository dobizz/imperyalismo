// Package driver connects the brains of package bots to the matches of this server. Each bot has a
// goroutine of its own, and nothing that a brain does holds up the goroutine of a match. A bot sees its
// match through the same feed of vision as a player, and its commands go the same way as a player's.
package driver

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

const (
	// scanEvery is the time between two looks for seats that need a bot.
	scanEvery = time.Second
	// thinkTime is the longest that a decision may take, unless the interval of the level is shorter.
	thinkTime = time.Second
)

// Match is a match that runs on this server, such as [match.Running].
type Match interface {
	Attach(ctx context.Context, seat kernel.Seat, v match.Viewer) (detach func(), err error)
	Submit(ctx context.Context, seat kernel.Seat, source store.Source, id kernel.CommandID, payload []byte) (kernel.Receipt, error)
	Seats() []store.Seat
	Tick() kernel.Tick
	Done() <-chan struct{}
	// Away and Caretake are for caretakers, as in [match.Match].
	Away(seat kernel.Seat) bool
	Caretake(ctx context.Context, seat kernel.Seat, v match.Viewer, dismissed func()) (*match.Care, error)
}

// Config describes a Driver. Matches, Content and Limits are required.
type Config struct {
	// Matches returns the matches that run on this server.
	Matches func() map[store.MatchID]Match
	Content *content.Set
	// Limits are those of the gateway: a bot has the limits of a player in its seat.
	Limits *gateway.Limits
	// Brain starts the brain of a bot, or is nil for one that does nothing.
	Brain bots.New
	// Caretaker starts the brain of a bot that looks after the nation of a player who is away. If it is nil, nobody does.
	Caretaker bots.New
	// Thinkers is how many brains may think at the same time, or 0 for half of the processors.
	Thinkers int
	Metrics  *telemetry.Bots
	Logger   *slog.Logger
}

// Driver runs a bot for each seat of a running match that a bot controls, and a caretaker for each whose player is away.
type Driver struct {
	config Config
	// thinking has a value for each brain that thinks now.
	thinking chan struct{}
	work     sync.WaitGroup
}

type seatKey struct {
	match store.MatchID
	seat  kernel.Seat
}

// New returns a Driver. Call Run to start it.
func New(config Config) *Driver {
	if config.Brain == nil {
		config.Brain = bots.Idle
	}
	if config.Metrics == nil {
		config.Metrics = telemetry.NewMetrics().Bots()
	}
	config.Logger = cmp.Or(config.Logger, slog.New(slog.DiscardHandler))
	config.Thinkers = cmp.Or(config.Thinkers, max(1, runtime.GOMAXPROCS(0)/2))
	return &Driver{config: config, thinking: make(chan struct{}, config.Thinkers)}
}

// Run starts and stops bots until ctx ends, and returns once all have stopped. It does not wait for a brain
// that goes on after its time, whose answer nobody takes.
func (d *Driver) Run(ctx context.Context) {
	running := map[seatKey]*bot{}
	defer d.work.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for {
		d.sync(ctx, running)
		select {
		case <-ctx.Done():
			return
		case <-time.After(scanEvery):
		}
	}
}

// sync makes the bots that run those that are needed.
func (d *Driver) sync(ctx context.Context, running map[seatKey]*bot) {
	wanted := map[seatKey]*bot{}
	for id, m := range d.config.Matches() {
		for _, s := range m.Seats() {
			seat := kernel.Seat(s.No) //nolint:gosec // The database allows 1 to 16.
			switch {
			case s.Elimination != "":
			case s.Controller == store.ControllerBot:
				wanted[seatKey{id, seat}] = &bot{driver: d, id: id, match: m, seat: seat, level: s.BotLevel}
			case d.config.Caretaker != nil && m.Away(seat):
				wanted[seatKey{id, seat}] = &bot{driver: d, id: id, match: m, seat: seat, level: bots.CaretakerLevel, caretaker: true}
			}
		}
	}
	for key, b := range running {
		if w := wanted[key]; w == nil || w.match != b.match || w.level != b.level || w.caretaker != b.caretaker || b.unseated.Load() {
			b.stop()
			delete(running, key)
		}
	}
	for key, b := range wanted {
		if running[key] != nil {
			continue // Also one that has ended with its match, which is not started again.
		}
		turns, err := NewTurns(d.config.Content, b.level, b.seat)
		if err != nil { // The server does not start with such content.
			d.config.Logger.Error("a seat has no bot", "match", key.match, "seat", key.seat, "error", err)
			continue
		}
		running[key], b.turns = b, turns
		alive, stop := context.WithCancel(ctx)
		b.stop = stop
		b.due = make(chan sight, 1)
		d.work.Go(func() {
			defer stop()
			b.run(alive)
		})
	}
}

// bot is one bot. View runs in the goroutine of its match and everything else in the bot's own.
type bot struct {
	driver *Driver
	id     store.MatchID
	match  Match
	seat   kernel.Seat
	level  string
	// caretaker is set if the seat is that of a player who is away.
	caretaker bool
	care      *match.Care // Is nil for others.
	stop      context.CancelFunc

	turns Turns // Only View uses it.
	// busy is set from the moment that View hands over a sight until the bot is done with it. So there is
	// never more than one, and due has room for it.
	busy atomic.Bool
	due  chan sight
	mu   sync.Mutex
	// ran holds the results that the bot has not taken yet. Only its own commands run, so it stays small.
	ran []match.Ran

	player *Player     // Only the goroutine of the bot, or that of the brain while it thinks.
	last   kernel.Tick // When the command before runs.

	// unseated is set when the bot stops because a person has the seat, or is back. That person may leave before the driver looks again,
	// and then the seat needs a new bot.
	unseated atomic.Bool
}

type sight struct {
	view    *pb.ViewSnapshot
	changes *pb.ViewDelta
}

// View implements [match.Viewer]. It never waits: it keeps the results, and if the bot has a turn and is
// not still busy with the last one, takes from the feed what changed.
func (b *bot) View(feed *vision.Feed, ran []match.Ran) {
	if len(ran) > 0 {
		b.mu.Lock()
		b.ran = append(b.ran, ran...)
		b.mu.Unlock()
	}
	if !b.turns.Due(feed.Tick()) || b.busy.Load() {
		return
	}
	view, changes := feed.Catch()
	b.busy.Store(true)
	b.due <- sight{view, changes}
}

// Over implements [match.Viewer]. A bot that has lost or won has nothing left to do.
func (b *bot) Over(*pb.GameOver, []match.Ran) { b.stop() }

func (b *bot) logger() *slog.Logger {
	if b.caretaker { // Nobody may learn who is away, also not from the logs.
		return b.driver.config.Logger
	}
	return b.driver.config.Logger.With("match", string(b.id), "seat", int(b.seat))
}

func (b *bot) run(ctx context.Context) {
	brain := b.driver.config.Brain
	if b.caretaker {
		brain = b.driver.config.Caretaker
	}
	b.player = NewPlayer(PlayerConfig{
		Content: b.driver.config.Content, Brain: brain, Level: b.level, Caretaker: b.caretaker,
		Seed: newSeed(), NewID: newID,
	})
	detach, err := b.attach(ctx)
	if err != nil {
		b.unseated.Store(errors.Is(err, match.ErrNotAway))
		if ctx.Err() == nil && !errors.Is(err, match.ErrStopped) && !errors.Is(err, match.ErrGameOver) && !errors.Is(err, match.ErrNotAway) {
			b.logger().Error("bot does not start", "error", err)
		}
		return
	}
	defer detach()
	b.driver.config.Metrics.Running.Inc()
	defer b.driver.config.Metrics.Running.Dec()
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.match.Done():
			return
		case s := <-b.due:
			b.player.See(s.view, s.changes)
			if !b.turn(ctx) {
				return
			}
			b.busy.Store(false)
		}
	}
}

// attach lets the bot watch its seat.
func (b *bot) attach(ctx context.Context) (detach func(), err error) {
	if !b.caretaker {
		return b.match.Attach(ctx, b.seat, b)
	}
	b.care, err = b.match.Caretake(ctx, b.seat, b, func() { // The player is back.
		b.unseated.Store(true)
		b.stop()
	})
	if err != nil {
		return nil, err
	}
	return b.care.End, nil
}

// turn lets the brain decide and gives its commands to the match. It returns false if the bot has to stop.
func (b *bot) turn(ctx context.Context) bool {
	answer, ok := b.think(ctx)
	if !ok {
		return false
	}
	orders, refused := b.player.Orders(answer)
	b.driver.config.Metrics.Refused.Add(float64(refused))
	for _, o := range orders {
		if !b.submit(ctx, o) {
			return false
		}
	}
	return true
}

// think asks the brain, within its time and when a place to think is free. An answer that comes too late
// is thrown away. It returns false if the bot has to stop, which it does not wait for the brain to do.
func (b *bot) think(ctx context.Context) ([]*pb.Command, bool) {
	d := b.driver
	select {
	case d.thinking <- struct{}{}:
	case <-ctx.Done():
		return nil, false
	case <-b.match.Done():
		return nil, false
	}
	b.mu.Lock()
	ran := b.ran
	b.ran = nil
	b.mu.Unlock()
	for _, r := range ran {
		b.note(r.ID, r.Result, r.Tick)
	}

	deadline, cancel := context.WithTimeout(ctx, min(thinkTime, time.Duration(b.turns.interval)*match.TickLength))
	d.config.Metrics.Decisions.Inc()
	type decision struct {
		commands []*pb.Command
		err      error
	}
	answered := make(chan decision, 1)
	player := b.player
	go func() {
		defer func() { <-d.thinking }()
		started := time.Now()
		commands, err := player.Think(deadline)
		d.config.Metrics.Seconds.Observe(time.Since(started).Seconds())
		if err != nil {
			d.config.Metrics.Panics.Inc()
			b.logger().Error("bot crashed and starts afresh", "error", err)
		}
		answered <- decision{commands, err}
	}()

	var got decision
	returned := false
	select {
	case got = <-answered:
		returned = true
	case <-deadline.Done():
	}
	late := deadline.Err() != nil
	cancel()
	switch {
	case ctx.Err() != nil:
		return nil, false
	case !late:
		return got.commands, true
	}
	d.config.Metrics.Late.Inc()
	if !returned { // A bot never has two decisions at a time.
		select {
		case <-answered:
		case <-ctx.Done():
			return nil, false
		case <-b.match.Done():
			return nil, false
		}
	}
	return nil, true
}

// submit gives one command to the match, with the limits and checks of a player's.
func (b *bot) submit(ctx context.Context, o Order) bool {
	// As for a socket: the match places a command further ahead if storing it took long, and the one after
	// it must not overtake it.
	for b.match.Tick()+kernel.MinDelay < b.last {
		select {
		case <-ctx.Done():
			return false
		case <-b.match.Done():
			return false
		case <-time.After(match.TickLength / 4):
		}
	}
	if b.driver.config.Limits.Message(b.id, b.seat) != gateway.Allowed {
		b.note(o.ID, kernel.RateLimited, 0)
		return true
	}
	give := b.give
	if b.caretaker {
		give = b.care.Submit // It asks the match itself whether the player is still away.
	} else if !b.controls() {
		b.unseated.Store(true)
		return false // A person has the seat now.
	}
	receipt, err := give(ctx, o.ID, o.Payload)
	switch {
	case errors.Is(err, match.ErrNotAway):
		b.unseated.Store(true)
		return false
	case ctx.Err() != nil || errors.Is(err, match.ErrStopped):
		return false
	case errors.Is(err, match.ErrRefused):
		b.note(o.ID, kernel.Malformed, 0)
	case err != nil:
		b.logger().Error("command of a bot not submitted", "error", err)
	case receipt.Result != kernel.Waiting:
		b.note(o.ID, receipt.Result, 0)
	default: // View gets the result.
		b.last = receipt.Tick
	}
	return true
}

func (b *bot) give(ctx context.Context, id kernel.CommandID, payload []byte) (kernel.Receipt, error) {
	return b.match.Submit(ctx, b.seat, store.SourceBot, id, payload)
}

// note records the result of a command of the bot, and counts those that did not run.
func (b *bot) note(id kernel.CommandID, result kernel.Result, tick kernel.Tick) {
	if b.player.Result(id, result, tick) && result != kernel.Accepted {
		b.driver.config.Metrics.Refused.Inc()
	}
}

// controls reports whether a bot still controls the seat.
func (b *bot) controls() bool {
	for _, s := range b.match.Seats() {
		if s.No == int(b.seat) {
			return s.Controller == store.ControllerBot
		}
	}
	return false
}

// newID returns a random UUID, as a browser would.
func newID() kernel.CommandID {
	var id kernel.CommandID
	_, _ = rand.Read(id[:]) // It never fails.
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return id
}

// newSeed returns a seed for a brain. It is not the seed of the match, which would tell where the deposits
// are.
func newSeed() uint64 {
	var seed [8]byte
	_, _ = rand.Read(seed[:])
	return binary.LittleEndian.Uint64(seed[:])
}
