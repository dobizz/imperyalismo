package bots_test

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

func TestIdleDoesNothing(t *testing.T) {
	brain := bots.Idle(bots.Game{Level: "easy"})
	if got := brain.Decide(t.Context(), bots.Turn{View: &pb.ViewSnapshot{}}); len(got) != 0 {
		t.Errorf("Decide() = %v", got)
	}
}
