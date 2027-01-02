package sockettest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

func view() *pb.ServerMessage {
	return &pb.ServerMessage{Message: &pb.ServerMessage_ViewDelta{ViewDelta: &pb.ViewDelta{}}}
}

func chat(body string) *pb.ServerMessage {
	return &pb.ServerMessage{Message: &pb.ServerMessage_ChatMessage{ChatMessage: &pb.ChatMessage{Body: body}}}
}

func never(*pb.ServerMessage) bool { return false }

func TestUntilStopsAtTheMessage(t *testing.T) {
	t.Parallel()
	left := []*pb.ServerMessage{view(), chat("one"), chat("two")}
	read := func(context.Context) (*pb.ServerMessage, error) {
		m := left[0]
		left = left[1:]
		return m, nil
	}
	if err := Until(t.Context(), time.Minute, "chat", read, func(m *pb.ServerMessage) bool { return m.GetChatMessage() != nil }); err != nil || len(left) != 1 {
		t.Errorf("%v with %d messages left, want one", err, len(left))
	}
}

// Messages that go on to come do not make the wait longer.
func TestUntilHasALimitForTheWholeWait(t *testing.T) {
	t.Parallel()
	for name, read := range map[string]func(context.Context) (*pb.ServerMessage, error){
		"views go on": func(context.Context) (*pb.ServerMessage, error) {
			time.Sleep(700 * time.Millisecond)
			return view(), nil
		},
		"silence": func(ctx context.Context) (*pb.ServerMessage, error) { <-ctx.Done(); return nil, ctx.Err() },
	} {
		t.Run(name, func(t *testing.T) {
			wait.Bubble(t, func(t *testing.T) {
				start := time.Now()
				err := Until(t.Context(), 30*time.Second, "a word", read, never)
				if took := time.Since(start); took < 30*time.Second || took > 31*time.Second || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "for a word, but got") {
					t.Errorf("after %v: %v", took, err)
				}
			})
		})
	}
}

func TestUntilTellsWhatCameInstead(t *testing.T) {
	t.Parallel()
	gone, n := errors.New("gone"), 0
	read := func(context.Context) (*pb.ServerMessage, error) {
		n++
		switch {
		case n <= 3:
			return view(), nil
		case n == 4:
			return chat("the oldest"), nil
		case n < 4+maxListed:
			return chat("hello"), nil
		case n == 4+maxListed:
			return chat(strings.Repeat("a", 2*maxText)), nil
		}
		return nil, gone
	}
	err := Until(t.Context(), time.Minute, "a word", read, never)
	if !errors.Is(err, gone) {
		t.Fatalf("%v does not wrap the error", err)
	}
	text := err.Error()
	if !strings.Contains(text, "3 views and 11 other messages") || strings.Count(text, "hello") != maxListed-1 ||
		strings.Contains(text, "the oldest") || strings.Contains(text, strings.Repeat("a", maxText)) {
		t.Errorf("error %q", text)
	}
}
