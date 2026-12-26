package gateway

import (
	"context"
	"sync"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// maxViews is how many views can wait to be sent: one second of play.
	maxViews = 5
	// maxBehind is how many views in a row a client may miss before the server gives up: ten seconds.
	maxBehind = 50
	// maxReplies is how many other messages can wait. It leaves room for all results and for an answer to
	// everything that the rate limits let through at once, so that a flood ends as one, and for what all others can
	// say at once.
	maxReplies = 2*maxUnanswered + messageBurst + excessBurst + maxSeats*chatBurst
	// maxSeats is how many seats a match can have.
	maxSeats = 16
)

// pace says how a client copes with the views.
type pace int

const (
	keepsUp pace = iota
	// behind means that the next view must not be made.
	behind
	tooSlow
)

// outbox holds the messages that wait to be sent to one client. Nobody ever waits to put one in. A
// client that is a second behind gets no views until it has taken all that wait, and then a snapshot.
type outbox struct {
	mu      sync.Mutex
	replies []*pb.ServerMessage // Everything but views.
	views   []*pb.ServerMessage
	later   []*pb.ServerMessage // What has to wait for the first view.
	begun   bool                // The first view was shown.
	missed  int                 // Views in a row that were not made.
	filled  chan struct{}       // Has a value if there may be something to send.
}

func newOutbox() outbox { return outbox{filled: make(chan struct{}, 1)} }

// reply adds a message that is not a view, and reports whether there was room.
func (o *outbox) reply(message *pb.ServerMessage) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.replies) >= maxReplies {
		return false
	}
	o.replies = append(o.replies, message)
	o.signal()
	return true
}

// step says whether the next view should be made and shown. Call it once for each.
func (o *outbox) step() pace {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.views) == 0 || o.missed == 0 && len(o.views) < maxViews {
		o.missed = 0
		return keepsUp
	}
	o.missed++
	if o.missed > maxBehind {
		return tooSlow
	}
	return behind
}

// show adds a view, for which step has made sure that there is room.
func (o *outbox) show(view *pb.ServerMessage) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.views = append(append(o.views, view), o.later...)
	o.later, o.begun = nil, true
	o.signal()
}

// follow adds a message that must not overtake the views before it, of which there is at least one. It is for the few
// that come once.
func (o *outbox) follow(message *pb.ServerMessage) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.begun {
		o.later = append(o.later, message)
		return
	}
	o.views = append(o.views, message)
	o.signal()
}

// finish makes a message the last one. The views that wait would show a game that is over, so they are dropped.
func (o *outbox) finish(message *pb.ServerMessage) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.views, o.later = []*pb.ServerMessage{message}, nil
	o.signal()
}

func (o *outbox) signal() {
	select {
	case o.filled <- struct{}{}:
	default:
	}
}

// next waits for the next message to send. It returns false when ctx ends. Replies come before views.
func (o *outbox) next(ctx context.Context) (*pb.ServerMessage, bool) {
	for {
		if ctx.Err() != nil {
			return nil, false
		}
		if message := o.take(); message != nil {
			return message, true
		}
		select {
		case <-ctx.Done():
		case <-o.filled:
		}
	}
}

func (o *outbox) take() *pb.ServerMessage {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, list := range []*[]*pb.ServerMessage{&o.replies, &o.views} {
		if len(*list) > 0 {
			message := (*list)[0]
			(*list)[0] = nil
			*list = (*list)[1:]
			return message
		}
	}
	return nil
}
