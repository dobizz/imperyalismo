package driver

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/gateway"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// maxCommands is the most commands that the server takes from one decision.
const maxCommands = 50

// ErrPanic reports a brain that crashed. The error says where, but holds nothing of what the brain saw.
var ErrPanic = errors.New("panic in a brain")

// PlayerConfig describes a Player. All fields but Caretaker are required.
type PlayerConfig struct {
	Content *content.Set
	Brain   bots.New
	Level   string
	Seed    uint64
	// Caretaker is set for one that looks after the nation of a player who is away. All commands that a caretaker may not
	// give are refused, whatever the brain is.
	Caretaker bool
	// NewID returns an ID that the seat has not used.
	NewID func() kernel.CommandID
}

// Player holds everything about one bot but the match: its brain, the view and the commands that wait for
// their result. It starts no goroutines and reads no clock. Whoever uses it takes the view from a feed,
// calls See, Think and Orders, gives the orders to the match and reports their results, all one at a time.
type Player struct {
	config PlayerConfig
	brain  bots.Brain // Is nil until it is needed, and after a crash.
	mirror mirror
	view   *pb.ViewSnapshot
	copies copies
	// sent holds the commands without a result, by ID.
	sent    map[kernel.CommandID]*pb.Command
	results []bots.Result // For the next turn.
}

// Order is a command, ready for the match.
type Order struct {
	ID      kernel.CommandID
	Payload []byte
}

// NewPlayer returns a Player that has seen nothing.
func NewPlayer(config PlayerConfig) *Player {
	return &Player{config: config, sent: map[kernel.CommandID]*pb.Command{}}
}

// See takes what [vision.Feed.Catch] returns. Every result of it must come here, in order.
func (p *Player) See(view *pb.ViewSnapshot, changes *pb.ViewDelta) {
	p.mirror.update(view, changes)
	p.view = view
}

// Think asks the brain what to do with the last view. If the brain crashes, its memory is gone, and the
// next call starts a new one.
func (p *Player) Think(ctx context.Context) (answer []*pb.Command, err error) {
	defer func() {
		if reason := recover(); reason != nil {
			p.brain, p.results, p.copies = nil, nil, copies{}
			clear(p.sent)
			// The value of the panic may hold what the brain saw, so only its type is told.
			answer, err = nil, fmt.Errorf("%w: %T\n%s", ErrPanic, reason, debug.Stack())
		}
	}()
	p.view.Hexes = nil // The mirror has them all.
	view := p.copies.of(p.view)
	view.Hexes = p.mirror.runs()
	if p.brain == nil {
		p.brain = p.config.Brain(bots.Game{
			Content: p.config.Content, Nation: view.GetNation(), Level: p.config.Level, Seed: p.config.Seed,
		})
	}
	turn := bots.Turn{View: view, Results: p.results}
	p.results = nil
	return p.brain.Decide(ctx, turn), nil
}

// Orders gives the commands of a brain their IDs and encodes them as a player's are. It takes at most
// maxCommands, and returns how many it refused. One that cannot be encoded, or that a caretaker may not give, gets its
// result at once.
func (p *Player) Orders(answer []*pb.Command) (orders []Order, refused int) {
	if len(answer) > maxCommands {
		refused, answer = len(answer)-maxCommands, answer[:maxCommands]
	}
	for _, command := range answer {
		if command == nil {
			refused++
			continue
		}
		id := p.config.NewID()
		command.ClientCommandId = gateway.FormatCommandID(id)
		p.sent[id] = command
		if p.config.Caretaker && !caretakerMay(p.view, command) {
			refused++
			p.Result(id, kernel.NotAble, 0)
			continue
		}
		_, payload, err := gateway.EncodeCommand(command)
		if err != nil {
			refused++
			p.Result(id, kernel.Malformed, 0)
			continue
		}
		orders = append(orders, Order{id, payload})
	}
	return orders, refused
}

// Result notes what became of a command, and reports whether it was one of this player that waited.
func (p *Player) Result(id kernel.CommandID, result kernel.Result, tick kernel.Tick) bool {
	command, ok := p.sent[id]
	if ok {
		delete(p.sent, id)
		p.results = append(p.results, bots.Result{Command: command, Result: &pb.CommandResult{
			ClientCommandId: command.GetClientCommandId(),
			Code:            pb.CommandResultCode(result), // The numbers are the same.
			Tick:            uint32(tick),                 //nolint:gosec // 32 bits last 27 years.
		}})
	}
	return ok
}
