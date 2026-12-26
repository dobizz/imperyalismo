package bots

import (
	"context"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// Game is what a brain knows from its start.
type Game struct {
	// Content is the public data of the game, from which the catalogue of a client is made. It must not be
	// changed.
	Content *content.Set
	// Nation is the key of the nation that the brain plays.
	Nation string
	// Level is easy, medium, hard or insane.
	Level string
	// Seed is for every choice that a brain leaves to chance.
	Seed uint64
}

// Turn is what a brain gets to decide on.
type Turn struct {
	// View is what the nation knows now. The brain may keep it, but must not change it: the views of later turns share
	// what is still the same.
	View *pb.ViewSnapshot
	// Results holds the commands of the brain whose fate is known since its last turn.
	Results []Result
}

// Result says what became of a command.
type Result struct {
	// Command is the one that the brain returned, with the ID that it was given.
	Command *pb.Command
	Result  *pb.CommandResult
}

// Brain plays one nation. Its memory is its own, and is lost when the server restarts.
//
// A brain is repeatable: what it answers depends only on its seed, its memory and what it is given. So it
// reads no clock and uses no other source of chance. Decide is never called again before it has returned.
type Brain interface {
	// Decide returns the commands to give, in the order in which they should run, without their IDs. It
	// must return soon after ctx ends, because an answer that comes later is thrown away.
	Decide(ctx context.Context, turn Turn) []*pb.Command
}

// New starts a brain with an empty memory.
type New func(Game) Brain

// Idle returns a brain that never does anything. Tests and tools use it. All levels play with package planner.
func Idle(Game) Brain { return idle{} }

type idle struct{}

func (idle) Decide(context.Context, Turn) []*pb.Command { return nil }
