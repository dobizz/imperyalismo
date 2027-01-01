package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// benchMatch is a match whose ticks the benchmark runs itself, so that it can time their parts.
type benchMatch struct {
	*state.Match
	seats   []store.Seat
	viewers chan match.Viewer
	feeds   chan *vision.Feed
}

func (m *benchMatch) Attach(_ context.Context, seat kernel.Seat, v match.Viewer) (func(), error) {
	feed, _ := m.Feed(seat)
	m.feeds <- feed
	m.viewers <- v
	return func() {}, nil
}

func (m *benchMatch) Submit(context.Context, kernel.Seat, store.Source, kernel.CommandID, []byte) (kernel.Receipt, error) {
	return kernel.Receipt{}, match.ErrStopped
}

func (m *benchMatch) Preview(context.Context, kernel.Seat, *pb.PreviewOrders) (*pb.OrdersPreview, error) {
	return nil, match.ErrNoView
}

func (m *benchMatch) Order(context.Context, kernel.Seat, store.AgentRight, kernel.CommandID, []byte) (match.Ran, error) {
	return match.Ran{}, match.ErrStopped
}

func (m *benchMatch) Confirm(context.Context, kernel.Seat, kernel.CommandID, []byte) (match.Ran, error) {
	return match.Ran{}, match.ErrStopped
}

func (m *benchMatch) Cedes(context.Context, kernel.Seat, []byte) (gives, unsure bool, err error) {
	return false, false, match.ErrNoView
}

func (m *benchMatch) Look(context.Context, kernel.Seat) (*pb.ViewSnapshot, error) {
	return nil, match.ErrNoView
}

func (m *benchMatch) Try(context.Context, kernel.Seat, []byte) (kernel.Result, error) {
	return 0, match.ErrNoView
}

func (m *benchMatch) AwayReport(context.Context, kernel.Seat, store.UserID, store.Visit) (*pb.AwayReport, error) {
	return nil, nil //nolint:nilnil // As in a match that has just begun.
}

func (m *benchMatch) Seats() []store.Seat   { return m.seats }
func (m *benchMatch) Tick() kernel.Tick     { return 0 }
func (m *benchMatch) Done() <-chan struct{} { return nil }

// BenchmarkSixteenSockets measures how long a match waits for 16 connections after a tick, with 200 units for
// each nation and clients that read everything over the loopback device. The target for a whole tick is
// 20 ms at p99. Ticks follow each other at once, so the machine is far busier than a real server.
func BenchmarkSixteenSockets(b *testing.B) {
	for _, bm := range []struct {
		name  string
		every int
	}{{"every unit moves", 1}, {"one in five moves", 5}, {"one in fifty moves", 50}} {
		b.Run(bm.name, func(b *testing.B) { benchmarkSockets(b, bm.every) })
	}
}

func benchmarkSockets(b *testing.B, every int) {
	set, err := gameData()
	if err != nil {
		b.Fatal(err)
	}
	m := &benchMatch{viewers: make(chan match.Viewer, 1), feeds: make(chan *vision.Feed, 1)}
	seats := map[kernel.Seat]string{}
	tickets := &fakeStore{tickets: map[string]store.SocketTicket{}}
	for key := range set.Playable() {
		if no := len(seats) + 1; no <= kernel.MaxSeats {
			seats[kernel.Seat(no)] = key //nolint:gosec // At most 16.
			m.seats = append(m.seats, store.Seat{No: no, User: store.UserID(key), Controller: store.ControllerHuman})
			tickets.tickets[string(hash(key))] = store.SocketTicket{User: store.UserID(key), Match: matchID, Session: []byte(key)}
		}
	}
	if m.Match, err = state.New(state.Config{Content: set, Seed: []byte("sixteen byte seed"), Seats: seats}); err != nil {
		b.Fatal(err)
	}
	units := settle(b, m.State().World)

	ctx, cancel := context.WithCancel(b.Context())
	g := New(Config{PublicURL: origin, Store: tickets, Gate: openGate{}, Running: func(store.MatchID) (Match, bool) { return m, true }})
	stopped := make(chan struct{})
	go func() { g.Run(ctx); close(stopped) }()
	mux := http.NewServeMux()
	g.Register(mux)
	server := httptest.NewServer(mux)
	b.Cleanup(func() { cancel(); wait.Receive(b, time.Minute, "the gateway to stop", stopped); server.Close() })
	wait.Until(b, 30*time.Second, "the gateway to run", g.running)

	var received atomic.Int64
	var viewers []match.Viewer
	var feeds []*vision.Feed
	for _, key := range seats {
		conn, _, err := websocket.Dial(ctx, "ws"+server.URL[4:]+"/ws/matches/"+string(matchID), &websocket.DialOptions{ //nolint:bodyclose // Dial closes it.
			HTTPHeader: http.Header{"Origin": {origin}}, Subprotocols: []string{subprotocol, ticketPrefix + key},
		})
		if err != nil {
			b.Fatal(err)
		}
		conn.SetReadLimit(-1)
		data, _ := proto.Marshal(&pb.ClientMessage{Message: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1}}})
		if err := conn.Write(ctx, websocket.MessageBinary, data); err != nil {
			b.Fatal(err)
		}
		go func() {
			for {
				_, data, err := conn.Read(context.Background())
				if err != nil {
					return
				}
				received.Add(int64(len(data)))
			}
		}()
		feeds = append(feeds, wait.Receive(b, time.Minute, "the feed of "+key, m.feeds))
		viewers = append(viewers, wait.Receive(b, time.Minute, "the viewer of "+key, m.viewers))
	}
	show := func() time.Duration {
		start := time.Now()
		for i, v := range viewers {
			v.View(feeds[i], nil)
		}
		return time.Since(start)
	}
	show() // The snapshots.
	time.Sleep(100 * time.Millisecond)
	received.Store(0)

	var times []time.Duration
	w := m.State().World
	for tick := 0; b.Loop(); tick++ {
		b.StopTimer()
		for i := tick % every; i < len(units); i += every {
			u, _ := w.Unit(units[i])
			next := u.Hex.Neighbours()
			if err := w.MoveUnit(u.ID, next[(tick/every+i)%len(next)]); err != nil {
				b.Fatal(err)
			}
		}
		if err := m.Step(); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		times = append(times, show())
		b.StopTimer()
		time.Sleep(5 * time.Millisecond) // Lets the clients keep up, so that nobody moves to snapshots.
		b.StartTimer()
	}
	slices.Sort(times)
	b.ReportMetric(float64(times[len(times)/2].Microseconds()), "p50-µs")
	b.ReportMetric(float64(times[len(times)*99/100].Microseconds()), "p99-µs")
	b.ReportMetric(float64(received.Load())/float64(len(times)*len(viewers)), "bytes/view")
}

// settle gives each nation 200 units on its own land.
func settle(b *testing.B, w *world.World) (units []world.UnitID) {
	b.Helper()
	land := map[world.NationID][]world.Hex{}
	for row := range world.Height {
		for col := range world.Width {
			h, err := world.HexAt(col, row)
			if err != nil {
				b.Fatal(err)
			}
			if p, ok := w.Province(w.Tile(h).Province); ok && p.Owner != 0 {
				land[p.Owner] = append(land[p.Owner], h)
			}
		}
	}
	var kind string
	for key := range w.Content().Units.All() {
		kind = key
		break
	}
	for n := range w.Nations() {
		for i := range 200 {
			id, err := w.AddUnit(n.ID, kind, land[n.ID][i*7%len(land[n.ID])])
			if err != nil {
				b.Fatal(err)
			}
			units = append(units, id)
		}
	}
	return units
}
