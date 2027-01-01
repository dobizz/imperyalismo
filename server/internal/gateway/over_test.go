package gateway

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func resign(n int) *pb.ClientMessage {
	return &pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
		ClientCommandId: commandID(n), Intention: &pb.Command_Resign{Resign: &pb.Resign{}},
	}}}
}

// over reads until the game is over, and then until the socket closes. Nothing may come in between.
func (p *player) over() *pb.GameOver {
	p.t.Helper()
	over := p.until("the end of the game", func(m *pb.ServerMessage) bool { return m.GetGameOver() != nil }).GetGameOver()
	if _, after := p.untilClosed(errGameOver); len(after) != 0 {
		p.t.Errorf("after the end came %v", after)
	}
	return over
}

func (s *site) wantOver(what string, got *pb.GameOver, want *pb.GameOver) {
	s.t.Helper()
	want.Tick = got.GetTick()
	if !proto.Equal(got, want) || got.GetTick() == 0 {
		s.t.Errorf("%s is told %v, want %v", what, got, want)
	}
}

// A player who has lost is told so and sees nothing of the match any more, also after coming back. The others play on.
func TestLoserIsToldAndCutOff(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		alice.say(resign(1))
		if r := alice.result(); r.GetCode() != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
			t.Errorf("result %v", r)
		}
		resigned := &pb.GameOver{Route: pb.EliminationRoute_ELIMINATION_ROUTE_RESIGNED}
		s.wantOver("alice", alice.over(), resigned)
		again := s.connect("alice")
		again.say(hello(protocolVersion))
		if again.next().GetWelcome() == nil {
			t.Error("no Welcome")
		}
		if over := again.next().GetGameOver(); !proto.Equal(over, resigned) {
			t.Errorf("after coming back: %v", over)
		}
		again.wantClosed(errGameOver)

		bob.until("the news that alice has lost", func(m *pb.ServerMessage) bool {
			if m.GetGameOver() != nil {
				t.Fatal("bob has lost too")
			}
			return slices.ContainsFunc(m.GetViewDelta().GetEliminated(), func(x *pb.EliminatedNation) bool { return x.GetNation() == aliceNation })
		})
		// Nobody can write to her any more.
		seats := s.match.Seats()
		seats[0].Elimination = store.EliminationResigned
		s.match.set(seats)
		bob.say(sendChat(1, aliceNation, "are you there"))
		if got := bob.chatUntil(1).results; got[0] != badNation {
			t.Errorf("chat to a loser: %v", got)
		}
	})
}

// The end of a match stops it at once, but everybody still learns how it went.
func TestEverybodyLearnsOfTheEnd(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		bob, _ := s.join("bob")
		third := bot{s.match}
		third.resign(t, 3)
		alice.say(resign(1))
		s.wantOver("alice", alice.over(), &pb.GameOver{
			Route: pb.EliminationRoute_ELIMINATION_ROUTE_RESIGNED, MatchOver: true, Winner: bobNation,
		})
		wait.Receive(t, time.Minute, "the match to end", s.match.Done())
		time.Sleep(time.Second) // Bob was slow to read, and the match has ended long ago.
		s.wantOver("bob", bob.over(), &pb.GameOver{MatchOver: true, Won: true, Winner: bobNation})
		late := s.connect("bob")
		late.say(hello(protocolVersion))
		late.wantClosed(errMatchStopped)
	})
}

// bot plays without a socket.
type bot struct{ match *fakeRunning }

func (b bot) resign(t *testing.T, seat kernel.Seat) {
	t.Helper()
	id, payload, err := EncodeCommand(resign(9).GetCommand())
	if err == nil {
		_, err = b.match.Submit(t.Context(), seat, store.SourceBot, id, payload)
	}
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * match.TickLength)
}
