package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

// browser is a signed-in player at a running server. The session token is the name.
type browser struct {
	t    *testing.T
	addr string
	name string
	user store.UserID
	conn *websocket.Conn
}

func newBrowser(t *testing.T, data *store.Store, addr, name string) *browser {
	t.Helper()
	user, err := data.SignIn(t.Context(), store.Identity{Issuer: "test", Subject: name}, "")
	if err != nil {
		t.Fatal(err)
	}
	token := sha256.Sum256([]byte(name))
	if err := data.CreateSession(t.Context(), user.ID, token[:], "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, addr: addr, name: name, user: user.ID}
}

// ask sends a request as the page would and returns the status and the answer.
func (b *browser) ask(method, path, body string) (int, []byte) {
	b.t.Helper()
	r, err := http.NewRequestWithContext(b.t.Context(), method, "http://"+b.addr+"/api/matches"+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	r.Header.Set("Origin", testOrigin)
	r.AddCookie(&http.Cookie{Name: "session", Value: b.name}) //nolint:gosec // A request cookie has no flags.
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return res.StatusCode, answer
}

func (b *browser) ticket(id store.MatchID) string {
	b.t.Helper()
	status, body := b.ask(http.MethodPost, "/"+string(id)+"/ticket", "")
	var answer struct{ Ticket string }
	if err := json.Unmarshal(body, &answer); err != nil || status != http.StatusCreated {
		b.t.Fatalf("status %d, %v", status, err)
	}
	return answer.Ticket
}

// join opens a socket and returns the first view.
func (b *browser) join(id store.MatchID, ticket string) (*pb.ViewSnapshot, error) {
	b.t.Helper()
	if err := b.open(id, ticket); err != nil {
		return nil, err
	}
	if m := b.next(); m.GetWelcome() == nil {
		b.t.Fatalf("got %v, want a welcome", m)
	}
	return b.next().GetViewSnapshot(), nil
}

// open opens a socket and says hello.
func (b *browser) open(id store.MatchID, ticket string) error {
	b.t.Helper()
	conn, _, err := websocket.Dial(b.t.Context(), "ws://"+b.addr+"/ws/matches/"+string(id), &websocket.DialOptions{ //nolint:bodyclose // Dial closes it.
		HTTPHeader: http.Header{"Origin": {testOrigin}}, Subprotocols: []string{"imperyalismo.v1", "ticket." + ticket},
	})
	if err != nil {
		return err
	}
	conn.SetReadLimit(1 << 20)
	b.t.Cleanup(func() { _ = conn.CloseNow() })
	b.conn = conn
	b.say(&pb.ClientMessage{Message: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1}}})
	return nil
}

func (b *browser) say(m *pb.ClientMessage) {
	b.t.Helper()
	data, err := proto.Marshal(m)
	if err == nil {
		err = b.conn.Write(b.t.Context(), websocket.MessageBinary, data)
	}
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *browser) read() (*pb.ServerMessage, error) {
	ctx, cancel := context.WithTimeout(b.t.Context(), 30*time.Second)
	defer cancel()
	_, data, err := b.conn.Read(ctx)
	m := &pb.ServerMessage{}
	if err == nil {
		err = proto.Unmarshal(data, m)
	}
	return m, err
}

// next returns the next message, but skips the history of the chat, which may come at any time after the Welcome.
func (b *browser) next() *pb.ServerMessage {
	b.t.Helper()
	for {
		m, err := b.read()
		if err != nil {
			b.t.Fatal(err)
		}
		if m.GetChatHistory() == nil {
			return m
		}
	}
}

func (b *browser) wantClosed(code websocket.StatusCode) {
	b.t.Helper()
	for range 1000 {
		if _, err := b.read(); err != nil {
			if closed, ok := errors.AsType[websocket.CloseError](err); !ok || closed.Code != code {
				b.t.Errorf("%s: closed with %v, want %d", b.name, err, code)
			}
			return
		}
	}
	b.t.Errorf("%s: still open", b.name)
}

// checkView checks that a view is that of the nation and shows foreign units only where it can see.
func checkView(t *testing.T, view *pb.ViewSnapshot, nation string) {
	t.Helper()
	if view.GetNation() != nation || len(view.GetHexes()) == 0 {
		t.Fatalf("the view is of %q with %d stretches of hexes, want %q", view.GetNation(), len(view.GetHexes()), nation)
	}
	visible, own := map[[2]uint32]bool{}, 0
	for _, run := range view.GetHexes() {
		if run.GetOwner() == nation {
			own++
		}
		for i := range uint32(len(run.GetTerrain())) { //nolint:gosec // At most the width of the map.
			visible[[2]uint32{run.GetColumn() + i, run.GetRow()}] = run.GetVisible()
		}
	}
	if own == 0 || len(visible) >= 360*150 {
		t.Errorf("%s owns %d stretches and knows %d hexes", nation, own, len(visible))
	}
	for _, u := range view.GetUnits() {
		if !visible[[2]uint32{u.GetColumn(), u.GetRow()}] {
			t.Errorf("%s sees a unit in the fog: %v", nation, u)
		}
	}
}

// This is the check of task P3-06 with nothing replaced: two people play a match that they started in the
// lobby.
func TestPlayersConnectToARunningMatch(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	data := store.New(pool)
	set, err := loadContent(testConfig().ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer // Read only after the server has stopped.
	a, stop := withDatabase(t, pool, telemetry.NewLogger(&logs))
	addr := a.public.listener.Addr().String()
	alice, bob := newBrowser(t, data, addr, "alice"), newBrowser(t, data, addr, "bob")

	rooms := lobby.New(data, billing.NewEntitlements(data), lobbyConfig(set))
	m, err := rooms.Create(t.Context(), alice.user, lobby.Settings{Name: "Test match", DurationDays: 7, Seats: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rooms.Join(t.Context(), bob.user, string(m.ID), ""); err != nil {
		t.Fatal(err)
	}
	if m, err = rooms.Start(t.Context(), alice.user, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the match to run", func() bool { _, ok := a.matches.Match(m.ID); return ok })

	ticket := alice.ticket(m.ID)
	for i, b := range []*browser{alice, bob} {
		use := ticket
		if b == bob {
			use = bob.ticket(m.ID)
		}
		view, err := b.join(m.ID, use)
		if err != nil {
			t.Fatal(err)
		}
		checkView(t, view, m.Seats[i].Nation)
	}
	if _, err := bob.join(m.ID, ticket); err == nil {
		t.Error("the ticket of alice worked again, for bob")
	}
	for range 3 {
		if alice.next().GetViewDelta() == nil || bob.next().GetViewDelta() == nil {
			t.Error("no delta after the snapshot")
		}
	}

	running, _ := a.matches.Match(m.ID)
	province := ""
	for key, nation := range set.Playable() {
		if key == m.Seats[0].Nation {
			province = string(nation.Capital)
		}
	}
	order := &pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
		ClientCommandId: "0b9d3c5e-51a4-4c1e-8b1e-6d1a6c0f0a01",
		Intention:       &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: province}},
	}}}
	for _, repeat := range []bool{false, true} {
		alice.say(order)
		result := alice.next()
		for result.GetCommandResult() == nil {
			result = alice.next()
		}
		if got := result.GetCommandResult(); got.GetCode() != pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED || (got.GetTick() == 0) != repeat {
			t.Errorf("repeat %v: result %v at tick %d", repeat, got, running.Tick())
		}
	}

	bob.say(&pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{Nonce: 1, Recipient: m.Seats[0].Nation, Body: " SECRET\nplan "}}})
	said := alice.next()
	for said.GetChatMessage() == nil {
		said = alice.next()
	}
	if got := said.GetChatMessage(); got.GetSender() != m.Seats[1].Nation || got.GetRecipient() != m.Seats[0].Nation || got.GetBody() != "SECRET plan" {
		t.Errorf("message = %v", got)
	}

	if _, err := pool.Exec(t.Context(), "UPDATE users SET status = 'banned' WHERE id = $1", alice.user); err != nil {
		t.Fatal(err)
	}
	alice.wantClosed(4003)
	closed := make(chan struct{})
	go func() { defer close(closed); bob.wantClosed(websocket.StatusGoingAway) }()
	stop()
	<-closed
	if text := logs.String(); strings.Contains(text, ticket) || strings.Contains(text, "SECRET") || !strings.Contains(text, `"route":"/ws/matches/{id}"`) || !strings.Contains(text, `"status":101`) {
		t.Errorf("want the handshake in the access log, but no ticket and no chat:\n%s", text)
	}
}

// This is the check of task P7-12 with nothing replaced: a seat goes from a person to a computer player and on to another
// person while the match runs.
func TestASeatChangesHandsInARunningMatch(t *testing.T) {
	t.Parallel()
	pool := storetest.New(t)
	data := store.New(pool)
	set, err := loadContent(testConfig().ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	a, stop := withDatabase(t, pool, slog.New(slog.DiscardHandler))
	defer stop()
	addr := a.public.listener.Addr().String()
	alice, bob, carol := newBrowser(t, data, addr, "alice"), newBrowser(t, data, addr, "bob"), newBrowser(t, data, addr, "carol")
	rooms := lobby.New(data, billing.NewEntitlements(data), lobbyConfig(set))
	m, err := rooms.Create(t.Context(), alice.user, lobby.Settings{Name: "Test match", DurationDays: 7, Seats: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rooms.Join(t.Context(), bob.user, string(m.ID), ""); err != nil {
		t.Fatal(err)
	}
	if m, err = rooms.Start(t.Context(), alice.user, string(m.ID)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the match to run", func() bool { _, ok := a.matches.Match(m.ID); return ok })
	path, nation := "/"+string(m.ID), m.Seats[1].Nation
	for _, b := range []*browser{alice, bob} {
		if _, err := b.join(m.ID, b.ticket(m.ID)); err != nil {
			t.Fatal(err)
		}
	}
	nonce := uint32(0)
	say := func(to, body string) {
		nonce++
		alice.say(&pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{Nonce: nonce, Recipient: to, Body: body}}})
	}
	hear := func(b *browser, want string) {
		t.Helper()
		m := b.next()
		for m.GetChatMessage() == nil {
			m = b.next()
		}
		if got := m.GetChatMessage().GetBody(); got != want {
			t.Errorf("%s reads %q, want %q", b.name, got, want)
		}
	}
	say(nation, "SECRET for bob")
	hear(bob, "SECRET for bob")
	say("", "hello everybody")
	hear(bob, "hello everybody")

	unused := bob.ticket(m.ID)
	if status, body := bob.ask(http.MethodDelete, path+"/seat", ""); status != http.StatusNoContent {
		t.Fatalf("leaving: %d %s", status, body)
	}
	bob.wantClosed(4004)
	if _, err := bob.join(m.ID, unused); err == nil {
		t.Error("an old ticket let bob in again")
	}
	if status, body := bob.ask(http.MethodPost, path+"/ticket", ""); status != http.StatusNotFound {
		t.Errorf("a new ticket for bob: %d %s", status, body)
	}
	eventually(t, "the bot to play", func() bool { return scrape(t, a, "bots_running 1") })
	if status, body := bob.ask(http.MethodPost, path+"/join", "{}"); status != http.StatusConflict || !strings.Contains(string(body), "left_match") {
		t.Errorf("bob comes back: %d %s", status, body)
	}

	if status, body := carol.ask(http.MethodPost, path+"/join", "{}"); status != http.StatusOK {
		t.Fatalf("joining late: %d %s", status, body)
	}
	eventually(t, "the bot to stop", func() bool { return scrape(t, a, "bots_running 0") })
	if err := carol.open(m.ID, carol.ticket(m.ID)); err != nil {
		t.Fatal(err)
	}
	var old []string
	var view *pb.ViewSnapshot
	for heard := false; !heard || view == nil; {
		m, err := carol.read()
		if err != nil {
			t.Fatal(err)
		}
		if m.GetViewSnapshot() != nil {
			view = m.GetViewSnapshot()
		}
		if m.GetAwayReport() != nil {
			t.Errorf("a report of the time of somebody else: %v", m)
		}
		if m.GetChatHistory() != nil {
			heard = true
			for _, said := range m.GetChatHistory().GetMessages() {
				old = append(old, said.GetBody())
			}
		}
	}
	checkView(t, view, nation)
	if !slices.Equal(old, []string{"hello everybody"}) {
		t.Errorf("carol reads %q", old)
	}
	say(nation, "for carol")
	hear(carol, "for carol")
}
