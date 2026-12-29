// Package sockettest helps tests that play a client of the gateway to wait for a message.
package sockettest

import (
	"context"
	"fmt"
	"strings"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// maxListed is how many of the messages that came instead an error lists, the newest ones.
	maxListed = 10
	// maxText is how much of each it shows, in bytes.
	maxText = 200
)

// Until reads messages until found reports true. The limit is for the whole wait and not for one message: a view comes
// with every tick, so a wait for something that never comes would not end otherwise. The error says what was awaited and
// what came instead, and wraps the one of read.
func Until(ctx context.Context, limit time.Duration, what string, read func(context.Context) (*pb.ServerMessage, error), found func(*pb.ServerMessage) bool) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	start, views := time.Now(), 0
	var others []string
	for {
		err := ctx.Err() // A read may succeed even so, if a message is there already.
		var m *pb.ServerMessage
		if err == nil {
			m, err = read(ctx)
		}
		if err != nil {
			return fmt.Errorf("waited %v for %s, but got %s: %w", time.Since(start).Round(time.Millisecond), what, list(views, others), err)
		}
		if found(m) {
			return nil
		}
		if m.GetViewDelta() != nil || m.GetViewSnapshot() != nil {
			views++
			continue
		}
		text := m.String()
		if len(text) > maxText {
			text = text[:maxText] + "..."
		}
		others = append(others, text)
	}
}

func list(views int, others []string) string {
	text := fmt.Sprintf("%d views and %d other messages", views, len(others))
	if len(others) == 0 {
		return text
	}
	if len(others) > maxListed {
		others = append([]string{"..."}, others[len(others)-maxListed:]...)
	}
	return text + " [" + strings.Join(others, " | ") + "]"
}
