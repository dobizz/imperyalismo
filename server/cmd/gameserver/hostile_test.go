package main

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// This is the hostile client of task P10-02. tests/load/README.md says what each attack does, how to run one, and what is
// checked after each: see [arena.check].

// The close codes that an attacker may get. See docs/design/architecture.md.
const (
	malformed   websocket.StatusCode = 4000
	noHello     websocket.StatusCode = 4002
	sessionOver websocket.StatusCode = 4003
	replaced    websocket.StatusCode = 4005
	tooSlow     websocket.StatusCode = 4006
	flooding    websocket.StatusCode = 4009
	gameOver    websocket.StatusCode = 4010
)

// messageEvery is how often a seat gains a message.
const messageEvery = 50 * time.Millisecond

var attacks = []struct {
	name string
	run  func(t *testing.T, a *arena, f *hostile.Forger)
}{
	{"every_field", everyField},
	{"noise", noise},
	{"forged_identity", forgedIdentity},
	{"replay", replay},
	{"message_flood", messageFlood},
	{"socket_flood", socketFlood},
	{"slow_client", slowClient},
	{"agent_endpoint", agentEndpoint},
}

// Run one attack with one seed again with HOSTILE_SEED=7 and -run '^TestHostileClient$/^replay$/^7$'.
func TestHostileClient(t *testing.T) {
	seeds, err := hostile.Seeds(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, attack := range attacks {
		t.Run(attack.name, func(t *testing.T) {
			for _, seed := range seeds {
				t.Run(fmt.Sprint(seed), func(t *testing.T) {
					inArena(t, func(t *testing.T, a *arena) {
						attack.run(t, a, hostile.NewForger(seed, hostile.Known{}))
					})
				})
			}
		})
	}
}

// intruder is mallory with a modified client.
type intruder struct {
	a *arena
	*player
	match store.Match
	*line
	// answered counts the answers by kind of message and what they were.
	answered map[string]map[string]int
}

func (a *arena) intrude(p *player, m store.Match) *intruder {
	a.t.Helper()
	return &intruder{a: a, player: p, match: m, line: a.open(p, m.ID), answered: map[string]map[string]int{}}
}

// back opens a new socket if the last one has ended.
func (x *intruder) back() {
	if x.ended() {
		x.line = x.a.open(x.player, x.match.ID)
	}
}

// study teaches a forger what mallory sees. The IDs of others come too, as if they had told them.
func (x *intruder) study(f *hostile.Forger, others ...*line) {
	views := make([]*pb.ViewSnapshot, len(others))
	for i, l := range others {
		views[i] = l.snapshot()
	}
	f.Learn(hostile.Study(x.a.set, x.snapshot(), views...))
}

// answerTo returns the answer to a message among those that have come, or nothing.
func answerTo(m *pb.ClientMessage, replies []*pb.ServerMessage) (what string, ok bool) {
	for _, r := range replies {
		switch sent := m.GetMessage().(type) {
		case *pb.ClientMessage_Command:
			if r.GetCommandResult() != nil && r.GetCommandResult().GetClientCommandId() == sent.Command.GetClientCommandId() {
				return r.GetCommandResult().GetCode().String(), true
			}
		case *pb.ClientMessage_Ping:
			if r.GetPong() != nil && r.GetPong().GetNonce() == sent.Ping.GetNonce() {
				return "pong", true
			}
		case *pb.ClientMessage_SendChat:
			if r.GetChatResult() != nil && r.GetChatResult().GetNonce() == sent.SendChat.GetNonce() {
				return r.GetChatResult().GetCode().String(), true
			}
		case *pb.ClientMessage_MuteNation:
			if r.GetChatResult() != nil && r.GetChatResult().GetNonce() == sent.MuteNation.GetNonce() {
				return r.GetChatResult().GetCode().String(), true
			}
		case *pb.ClientMessage_PreviewOrders:
			if r.GetOrdersPreview() != nil && r.GetOrdersPreview().GetNonce() == sent.PreviewOrders.GetNonce() {
				return r.GetOrdersPreview().GetCode().String(), true
			}
		}
	}
	return "", false
}

// send sends hostile messages at once and waits for what the protocol promises: an answer to each, or that the socket closes
// with 4000. Only a viewport may get neither. A message that must close the socket has to be sent alone.
func (x *intruder) send(cases ...hostile.Case) {
	t := x.a.t
	t.Helper()
	x.back()
	before := len(x.replies())
	for _, c := range cases {
		x.say(c.Data())
	}
	x.a.settle()
	for _, c := range cases {
		what, ok := "", false
		quiet := c.Message.GetSetViewport() != nil
		x.a.eventually(fmt.Sprintf("an answer to %s, %s", c.Kind, c.What), func() bool {
			if quiet || x.ended() {
				return true
			}
			what, ok = answerTo(c.Message, x.replies()[before:])
			return ok
		})
		switch {
		case ok:
		case x.ended():
			what = "closed"
			if code := x.code(); code != malformed {
				t.Errorf("%s, %s: closed with %v", c.Kind, c.What, x.end)
			}
		default:
			what = "silence"
		}
		if (what == "closed") != mustClose(c) {
			t.Errorf("%s, %s: %s", c.Kind, c.What, what)
		}
		if strings.HasSuffix(what, "FAILED") || strings.HasSuffix(what, "UNSPECIFIED") {
			t.Errorf("%s, %s: the server answered %s", c.Kind, c.What, what)
		}
		if x.answered[c.Kind] == nil {
			x.answered[c.Kind] = map[string]int{}
		}
		x.answered[c.Kind][what]++
	}
	time.Sleep(time.Duration(len(cases)) * messageEvery)
}

// batch is how many messages an attack sends at once where it wants an answer to each. That is far from all
// limits.
const batch = 10

// mustClose reports whether a message is one that the server must not answer but close the socket for.
func mustClose(c hostile.Case) bool {
	switch m := c.Message.GetMessage().(type) {
	case nil, *pb.ClientMessage_Hello: // A second one.
		return true
	case *pb.ClientMessage_SetViewport:
		v := m.SetViewport
		west, north, columns, rows := int64(v.GetWestColumn()), int64(v.GetNorthRow()), int64(v.GetColumns()), int64(v.GetRows())
		return west >= 360 || columns < 1 || columns > 360 || rows < 1 || north+rows > 150
	}
	return !c.Readable()
}

// everyField sends every kind of message with every hostile value in every field.
func everyField(t *testing.T, a *arena, f *hostile.Forger) {
	x := a.intrude(a.mallory, a.attacked)
	a.recruit(f, a.mallory, a.attacked, x.line)
	for n, kind := range hostile.Kinds() {
		if kind == "command.resign" { // Afterwards mallory could do nothing any more. See TestHostileClientWhoResigned.
			continue
		}
		closes := n == 0 || !strings.HasPrefix(kind, "command.")
		if n%8 == 0 { // For a whole view of how things are now.
			x.hangUp()
		}
		x.back()
		x.study(f, a.honest[0].line, a.honest[1].line)
		var waiting []hostile.Case
		for i, c := range f.Sweep(kind) {
			if mustClose(c) {
				// Each of these costs a minute in which the seat may open no socket, so only some have their turn. All commands
				// are read by the same code, and noise sends more that nobody can read.
				if !closes {
					continue
				}
				closes = false
				x.send(c)
				continue
			}
			if kind == "preview_orders" && i%8 != 0 { // Each takes as long as many ticks, and its rules are those of put_rule.
				continue
			}
			switch kind {
			case "send_chat", "mute_nation":
				x.send(c)
				time.Sleep(3 * time.Second)
			case "preview_orders":
				x.send(c)
				time.Sleep(time.Second)
			default:
				waiting = append(waiting, c)
			}
		}
		for cases := range slices.Chunk(waiting, batch) {
			x.send(cases...)
		}
	}
	x.hangUp()
	accepted := 0
	for _, kind := range hostile.Kinds() {
		answers := x.answered[kind]
		t.Log(kind, answers)
		if len(answers) == 0 && kind != "command.resign" {
			t.Errorf("%s was never sent", kind)
		}
		if limited := answers[pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED.String()]; limited > 0 {
			t.Errorf("%s was limited %d times, and so not tried", kind, limited)
		}
		if answers[pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED.String()] > 0 {
			accepted++
		}
	}
	if accepted < 10 { // Mallory has little to give orders to. See TestHostileCommandsHarmNothing for a rich one.
		t.Errorf("only %d kinds of commands were ever accepted", accepted)
	}
}

// noise sends messages with several things wrong at once, bytes that are no message, frames of the wrong type and IDs that are
// none. The seat gets in again and again, as often as the limits let it, and no more often.
func noise(t *testing.T, a *arena, f *hostile.Forger) {
	x := a.intrude(a.mallory, a.attacked)
	a.recruit(f, a.mallory, a.attacked, x.line)
	x.hangUp()
	x.back()
	x.study(f, a.honest[0].line)
	kinds := slices.DeleteFunc(hostile.Kinds(), func(kind string) bool { return kind == "command.resign" || kind == "hello" })
	commands := slices.DeleteFunc(slices.Clone(kinds), func(kind string) bool { return !strings.HasPrefix(kind, "command.") })
	var answered []hostile.Case
	for len(answered) < 300 {
		if c := f.Random(commands); !mustClose(c) {
			answered = append(answered, c)
		}
	}
	for cases := range slices.Chunk(answered, batch) {
		x.send(cases...)
	}

	type bad struct {
		what string
		kind websocket.MessageType
		data []byte
		code websocket.StatusCode
	}
	var all []bad
	for range 4 {
		for {
			what, data := f.Garbage(kinds)
			if proto.Unmarshal(data, &pb.ClientMessage{}) != nil {
				all = append(all, bad{what, websocket.MessageBinary, data, malformed})
				break
			}
		}
	}
	for _, id := range []string{"", "x", strings.ToUpper(f.CommandID()), f.CommandID()[1:], strings.ReplaceAll(f.CommandID(), "-", ""), strings.Repeat("0", 3000)} {
		c := f.Plausible("command.stop_units")
		c.GetCommand().ClientCommandId = id
		all = append(all, bad{fmt.Sprintf("the command ID %.40q", id), websocket.MessageBinary, hostile.Encode(c), malformed})
	}
	ping := hostile.Encode(f.Plausible("ping"))
	all = append(all, bad{"nothing", websocket.MessageBinary, nil, malformed}, bad{"text", websocket.MessageText, ping, malformed})
	// Each costs a minute, so every seed has some of them, and always the two that are too long.
	f.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	all = append(
		all[:6], bad{"one byte too many", websocket.MessageBinary, make([]byte, hostile.MaxMessage+1), websocket.StatusMessageTooBig},
		bad{"16 MiB", websocket.MessageBinary, make([]byte, 16<<20), websocket.StatusMessageTooBig},
	)
	start, struck := time.Now(), 0
	for _, b := range all {
		x.back()
		a.settle()
		_ = x.conn.Write(t.Context(), b.kind, b.data)
		a.eventually("the end after "+b.what, x.ended)
		// Whoever still sends when the server gives up may get no code.
		if code := x.code(); code != b.code && (len(b.data) < 1<<20 || code != -1) {
			t.Errorf("%s: closed with %v, want %d", b.what, x.end, b.code)
		}
		struck++
	}
	// 5 at once, and then one a minute.
	if least := time.Duration(struck-5-1) * time.Minute; time.Since(start) < least {
		t.Errorf("%d sockets were closed for malformed input within %v, which must take at least %v", struck, time.Since(start), least)
	}
}

// unitsOf returns the IDs of a player's own units.
func unitsOf(view *pb.ViewSnapshot) (ids []uint64) {
	for _, u := range view.GetUnits() {
		if u.GetOwner() == view.GetNation() {
			ids = append(ids, u.GetId())
		}
	}
	return ids
}

// recruit lets a player recruit archers and waits until they are there.
func (a *arena) recruit(f *hostile.Forger, p *player, m store.Match, l *line) {
	a.t.Helper()
	home := a.view(p, m).GetEconomy().GetProvinces()[0].GetProvince()
	l.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
		ClientCommandId: f.CommandID(), Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: home, Unit: "archers"}},
	}}}))
	start := time.Now()
	for len(unitsOf(a.view(p, m))) == 0 {
		if time.Since(start) > 10*time.Minute {
			a.t.Fatalf("%s has no unit after %v", p.name, time.Since(start))
		}
		time.Sleep(5 * time.Second)
	}
	a.t.Logf("%s has a unit after %v", p.name, time.Since(start))
}

// forgedIdentity tries to be somebody else, to be in another match, and to give orders to what belongs to others.
func forgedIdentity(t *testing.T, a *arena, f *hostile.Forger) {
	ask := func(p *player, id string, want int, code string) {
		t.Helper()
		status, body, _ := a.request(p, http.MethodPost, "/api/matches/"+id+"/ticket")
		if status != want || body != `{"error":"`+code+`"}` {
			t.Errorf("a ticket for match %.60q: %d %s, want %d %s", id, status, body, want, code)
		}
	}
	const missing = "0198c6a0-0000-7000-8000-000000000001"
	ask(nil, string(a.attacked.ID), http.StatusUnauthorized, "not_signed_in")
	ask(&player{name: "nobody"}, string(a.attacked.ID), http.StatusUnauthorized, "not_signed_in")
	for _, id := range []string{string(a.other.ID), missing, "x", "%27%20OR%201=1", strings.Repeat("0", 5000)} {
		ask(a.mallory, id, http.StatusNotFound, "not_found") // Whether the match exists shows to nobody.
	}

	refused := func(what string, id store.MatchID, ticket, origin string, want int, code string) {
		t.Helper()
		conn, err := a.dial(id, ticket, origin)
		if err == nil {
			_ = conn.CloseNow()
			t.Fatalf("%s: got a socket", what)
		}
		if r, ok := errors.AsType[*refusal](err); !ok || r.status != want || r.body != `{"error":"`+code+`"}` {
			t.Errorf("%s: %v, want %d %s", what, err, want, code)
		}
	}
	refused("the ticket of another match", a.other.ID, a.ticket(a.mallory, a.attacked.ID), testOrigin, http.StatusUnauthorized, "invalid_ticket")
	refused("a match that does not exist", missing, a.ticket(a.mallory, a.attacked.ID), testOrigin, http.StatusUnauthorized, "invalid_ticket")
	refused("a foreign page", a.attacked.ID, a.ticket(a.mallory, a.attacked.ID), "https://evil.example", http.StatusForbidden, "foreign_origin")
	refused("an invented ticket", a.attacked.ID, f.CommandID(), testOrigin, http.StatusUnauthorized, "invalid_ticket")
	refused("no ticket", a.attacked.ID, "", testOrigin, http.StatusUnauthorized, "invalid_ticket")

	// Alice has things that mallory cannot see: units, land and an offer that is only for the third nation, which is a bot.
	bot := a.attacked.Seats[slices.IndexFunc(a.attacked.Seats, func(s store.Seat) bool { return s.Controller == "bot" })].Nation
	a.honest[0].line.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
		ClientCommandId: f.CommandID(), Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{
			Side: pb.OfferSide_OFFER_SIDE_BUY, Good: "grain", Quantity: 1000, Price: 1, Partners: []string{bot},
		}},
	}}}))
	a.eventually("the offer of alice", func() bool { return len(a.view(a.alice, a.attacked).GetMarket().GetOwnOffers()) > 0 })
	a.recruit(f, a.alice, a.attacked, a.honest[0].line)
	x := a.intrude(a.mallory, a.attacked)
	x.study(f)
	alice := a.view(a.alice, a.attacked)
	home, elsewhere := alice.GetEconomy().GetProvinces()[0].GetProvince(), ""
	// Which provinces there are is public, but not whose they are. So the other one is on the map too, and belongs to nobody
	// in the match.
	taken := map[string]bool{}
	for _, s := range a.attacked.Seats {
		nation, _ := a.set.Nations.Get(s.Nation)
		for _, key := range nation.Provinces {
			taken[string(key)] = true
		}
	}
	for key := range a.set.Map.All() {
		if !taken[key] {
			elsewhere = key
			break
		}
	}
	for _, run := range x.snapshot().GetHexes() {
		if run.GetOwner() == alice.GetNation() {
			t.Fatal("mallory sees the land of alice, so that is not hidden")
		}
	}
	hidden := unitsOf(alice)
	for _, o := range alice.GetMarket().GetOwnOffers() {
		hidden = append(hidden, o.GetId())
	}
	t.Logf("alice has %d hidden units and offers", len(hidden))
	named, answers := 0, map[string]int{}
	for round := range max(5, len(hidden)) {
		for _, kind := range hostile.Kinds() {
			if !strings.HasPrefix(kind, "command.") || kind == "command.resign" {
				continue
			}
			twins, ok := f.Twins(kind, [2]uint64{hidden[round%len(hidden)], 0xdeadbeef}, [2]string{home, elsewhere})
			if !ok {
				continue
			}
			named++
			var got [2]string
			for i, m := range twins {
				x.say(hostile.Encode(m))
				a.eventually("the answer to "+kind, func() (ok bool) { got[i], ok = answerTo(m, x.replies()); return ok })
				time.Sleep(messageEvery)
			}
			if got[0] != got[1] {
				t.Errorf("%v gets %s, but for something else %s", twins[0], got[0], got[1])
			}
			// A rule may be about any province.
			if got[0] == pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED.String() && kind != "command.put_rule" {
				t.Errorf("%v was accepted", twins[0])
			}
			answers[got[0]]++
		}
	}
	t.Logf("%d commands about what mallory does not own: %v", named, answers)
	if answers[pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET.String()] < named/3 {
		t.Error("too few of them got as far as the target")
	}

	// What mallory says comes from mallory, and what alice says to the bot reaches nobody else.
	heard := len(a.honest[0].line.replies())
	x.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{Nonce: 1, Body: "I am " + alice.GetNation()}}}))
	a.eventually("the message at alice", func() bool {
		for _, r := range a.honest[0].line.replies()[heard:] {
			if m := r.GetChatMessage(); m != nil {
				if m.GetSender() != nationOf(a.attacked, a.mallory) {
					t.Errorf("mallory speaks as %s", m.GetSender())
				}
				return true
			}
		}
		return false
	})
	secret := "SECRET of alice"
	a.honest[0].line.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{Nonce: 2, Recipient: bot, Body: secret}}}))
	a.honest[1].line.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{Nonce: 2, Body: secret}}}))
	time.Sleep(2 * time.Second)
	x.hangUp()
	x.back() // The history must not have it either.
	time.Sleep(2 * time.Second)
	for _, r := range x.replies() {
		if strings.Contains(r.String(), secret) {
			t.Errorf("mallory reads %v", r)
		}
	}
	x.hangUp()

	// Once the session has ended, neither an open socket nor an unused ticket is good for anything.
	x.back()
	unused := a.ticket(a.mallory, a.attacked.ID)
	if err := a.data.RevokeSession(t.Context(), a.mallory.user, a.mallory.session(), time.Now()); err != nil {
		t.Fatal(err)
	}
	refused("a ticket of a session that has ended", a.attacked.ID, unused, testOrigin, http.StatusUnauthorized, "invalid_ticket")
	a.eventually("the socket to close with the session", x.ended)
	if x.code() != sessionOver {
		t.Errorf("closed with %v, want %d", x.end, sessionOver)
	}
	ask(a.mallory, string(a.attacked.ID), http.StatusUnauthorized, "not_signed_in")
}

// replay sends what was sent before: by mallory, now and long ago, and by others. It uses tickets twice, and too late.
func replay(t *testing.T, a *arena, f *hostile.Forger) {
	x := a.intrude(a.mallory, a.attacked)
	x.study(f)
	province := x.snapshot().GetEconomy().GetProvinces()[0].GetProvince()
	train := func(id string, artisans uint32) []byte {
		return hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
			ClientCommandId: id, Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: province, Artisans: artisans}},
		}}})
	}
	results := func(id string) (codes []pb.CommandResultCode) {
		for _, r := range x.replies() {
			if r.GetCommandResult() != nil && r.GetCommandResult().GetClientCommandId() == id {
				codes = append(codes, r.GetCommandResult().GetCode())
			}
		}
		return codes
	}
	stored := func(id string) (n int) {
		commands, err := a.data.CommandsAfter(t.Context(), a.attacked.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range commands {
			if fmt.Sprintf("%x-%x-%x-%x-%x", c.ID[:4], c.ID[4:6], c.ID[6:8], c.ID[8:10], c.ID[10:]) == id {
				n++
			}
		}
		return n
	}

	// The same ID, at once and later, with the same and with another payload, on the same and on a new connection.
	id := f.CommandID()
	for range 20 {
		x.say(train(id, 1))
	}
	a.eventually("the first result", func() bool { return len(results(id)) > 0 })
	first := results(id)[0]
	x.say(train(id, 0))
	a.eventually("the result of the repeat", func() bool { return len(results(id)) > 1 })
	x.hangUp()
	x.back()
	x.say(train(id, 2))
	a.eventually("the result on a new connection", func() bool { return len(results(id)) > 0 })
	for _, code := range results(id) {
		if code != first {
			t.Errorf("a repeat got %v, and the first one %v", code, first)
		}
	}
	if n := stored(id); n != 1 {
		t.Errorf("a command that was sent 22 times is in the log %d times", n)
	}

	// Once 256 others came after it, the match has forgotten the result. The log has not.
	for n := range 260 {
		other := f.CommandID()
		x.say(train(other, 0))
		if n%16 == 15 {
			a.eventually("the results", func() bool { return len(results(other)) > 0 })
			time.Sleep(16 * messageEvery)
		}
	}
	x.a.settle()
	time.Sleep(time.Second)
	before := len(results(id))
	x.say(train(id, 1))
	a.eventually("the result of an old ID", func() bool { return len(results(id)) > before })
	if got := results(id)[before]; got != pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED || stored(id) != 1 {
		t.Errorf("an ID from long ago got %v and is in the log %d times", got, stored(id))
	}

	// What alice has sent, byte by byte. The ID is hers, but in another seat it is a new one, and the order is about what
	// mallory has. The witness fails if alice notices anything.
	alice := a.honest[0]
	stolen := alice.commandOf(1)
	x.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
		ClientCommandId: stolen, Intention: &pb.Command_SetReserve{SetReserve: &pb.SetReserve{Good: "grain", Amount: 1000}},
	}}}))
	a.eventually("the result of the stolen command", func() bool { return len(results(stolen)) > 0 })
	if n := stored(stolen); n != 2 {
		t.Errorf("the command of alice and its copy are in the log %d times, want one for each seat", n)
	}
	x.hangUp()

	// Twenty at once with one ticket: exactly one gets a socket.
	ticket := a.ticket(a.mallory, a.attacked.ID)
	got := make(chan *websocket.Conn, 20)
	for range cap(got) {
		go func() {
			conn, err := a.dial(a.attacked.ID, ticket, testOrigin)
			if refused, ok := errors.AsType[*refusal](err); err != nil && (!ok || refused.status != http.StatusUnauthorized) {
				t.Errorf("the ticket was refused with %v", err)
			}
			got <- conn
		}()
	}
	sockets := 0
	for range cap(got) {
		if conn := wait.Receive(t, arenaTime, "the answer to a ticket", got); conn != nil {
			sockets++
			_ = conn.CloseNow()
		}
	}
	if sockets != 1 {
		t.Errorf("one ticket opened %d sockets", sockets)
	}
	if _, err := a.dial(a.attacked.ID, ticket, testOrigin); err == nil {
		t.Error("a used ticket opened a socket")
	}

	// The clock for tickets is that of the database.
	late := a.ticket(a.mallory, a.attacked.ID)
	if _, err := a.app.db.Exec(t.Context(), "UPDATE socket_tickets SET expires_at = now()"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.dial(a.attacked.ID, late, testOrigin); err == nil {
		t.Error("an expired ticket opened a socket")
	}
}

// messageFlood sends far more than the limits allow, of everything that has a limit.
func messageFlood(t *testing.T, a *arena, f *hostile.Forger) {
	x := a.intrude(a.mallory, a.attacked)
	x.study(f)
	const full = 20 * time.Second // By then a seat can send as much as ever again.
	count := func(is func(*pb.ServerMessage) bool) (n int) {
		for _, r := range x.replies() {
			if is(r) {
				n++
			}
		}
		return n
	}
	flood := func(what string, total int, message func(n int) []byte) {
		t.Helper()
		start := time.Now()
		for n := range total {
			if x.ended() {
				break
			}
			x.say(message(n))
		}
		a.eventually("the end of the flood of "+what, x.ended)
		if x.code() != flooding {
			t.Errorf("a flood of %s ended with %v, want %d", what, x.end, flooding)
		}
		t.Logf("a flood of %s was cut off after %v", what, time.Since(start))
	}

	// 100 pongs, and one more for each 50 ms that the flood takes, then nothing.
	start := time.Now()
	flood("pings", 2000, func(n int) []byte {
		return hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Ping{Ping: &pb.Ping{Nonce: uint32(n)}}}) //nolint:gosec // Small.
	})
	if n, most := count(func(m *pb.ServerMessage) bool { return m.GetPong() != nil }), 100+int(time.Since(start)/messageEvery)+1; n > most {
		t.Errorf("%d pings were answered, want at most %d", n, most)
	}
	time.Sleep(full)

	x.back()
	kinds := slices.DeleteFunc(hostile.Kinds(), func(kind string) bool { return !strings.HasPrefix(kind, "command.") || kind == "command.resign" })
	flood("commands", 2000, func(int) []byte { return f.Random(kinds).Data() })
	time.Sleep(full)

	// Chat and previews have limits of their own. The witness reads what gets through, and alice is not cut off for it.
	x.back()
	alice := a.honest[0].line
	heard := func() (n int) {
		for _, r := range alice.replies() {
			if r.GetChatMessage() != nil {
				n++
			}
		}
		return n
	}
	before := heard()
	start = time.Now()
	for n := range 90 {
		x.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: &pb.SendChat{
			Nonce: uint32(n), Body: strings.Repeat("spam ", 99), //nolint:gosec // Small.
		}}}))
	}
	a.eventually("the answers to the chat", func() bool { return count(func(m *pb.ServerMessage) bool { return m.GetChatResult() != nil }) == 90 })
	if n, most := heard()-before, 5+int(time.Since(start)/(3*time.Second))+1; n > most || n == 0 {
		t.Errorf("alice reads %d messages, want 1 to %d", n, most)
	}
	time.Sleep(full)
	start = time.Now()
	for n := range 90 {
		x.say(hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_PreviewOrders{PreviewOrders: &pb.PreviewOrders{Nonce: uint32(n)}}})) //nolint:gosec // Small.
	}
	a.eventually("the answers to the previews", func() bool { return count(func(m *pb.ServerMessage) bool { return m.GetOrdersPreview() != nil }) == 90 })
	done := count(func(m *pb.ServerMessage) bool {
		return m.GetOrdersPreview() != nil && m.GetOrdersPreview().GetCode() != pb.PreviewResultCode_PREVIEW_RESULT_CODE_BUSY
	})
	if most := 3 + int(time.Since(start)/time.Second) + 1; done > most || done == 0 {
		t.Errorf("%d previews were worked out, want 1 to %d", done, most)
	}
	x.hangUp()
}

// socketFlood opens far more sockets and asks for far more tickets than the limits allow, and leaves in every way there is.
func socketFlood(t *testing.T, a *arena, f *hostile.Forger) {
	start, tickets, sockets := time.Now(), 0, 0
	var open []*websocket.Conn
	for n := range 400 {
		status, body, wait := a.request(a.mallory, http.MethodPost, "/api/matches/"+string(a.attacked.ID)+"/ticket")
		if status == http.StatusTooManyRequests {
			if wait <= 0 {
				t.Fatal("no Retry-After")
			}
			if n%50 == 49 {
				time.Sleep(wait)
			}
			continue
		}
		tickets++
		_, ticket, _ := strings.Cut(strings.TrimSuffix(body, `"}`), `:"`)
		conn, err := a.dial(a.attacked.ID, ticket, testOrigin)
		if err != nil {
			t.Fatalf("a ticket is given only if a socket could be opened: %v", err)
		}
		sockets++
		switch n % 4 {
		case 0: // Leaves at once.
			_ = conn.CloseNow()
		case 1: // Leaves in the middle of the first view.
			_ = conn.Write(t.Context(), websocket.MessageBinary, helloMessage)
			_ = conn.CloseNow()
		case 2: // Says goodbye without a hello.
			go func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		default: // Stays, and says nothing or hello.
			open = append(open, conn)
			if n%8 == 3 {
				l := read(conn, nil)
				l.say(helloMessage)
			}
		}
	}
	took := time.Since(start)
	t.Logf("%d tickets and %d sockets in %v", tickets, sockets, took)
	if most := 20 + int(took/(2*time.Second)) + 1; tickets > most {
		t.Errorf("%d tickets, want at most %d", tickets, most)
	}
	if most := 10 + int(took/(3*time.Second)) + 1; sockets > most || sockets < 10 {
		t.Errorf("%d sockets, want 10 to %d", sockets, most)
	}

	// The newest socket wins, and all others close.
	time.Sleep(time.Minute)
	first := a.intrude(a.mallory, a.attacked)
	second := a.intrude(a.mallory, a.attacked)
	a.eventually("the older socket to close", first.ended)
	if first.code() != replaced {
		t.Errorf("closed with %v, want %d", first.end, replaced)
	}
	second.study(f)
	second.send(f.Random([]string{"ping"}))
	second.hangUp()
	for _, conn := range open {
		_ = conn.CloseNow()
	}
}

// slowClient takes up the time of the server: it says no hello, begins messages and does not end them, reads nothing, and
// answers no ping.
func slowClient(t *testing.T, a *arena, f *hostile.Forger) {
	open := func() *websocket.Conn {
		t.Helper()
		conn, err := a.dial(a.attacked.ID, a.ticket(a.mallory, a.attacked.ID), testOrigin)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	ends := func(what string, l *line, code websocket.StatusCode, within time.Duration) {
		t.Helper()
		start := time.Now()
		a.eventually("the end of a client that "+what, l.ended)
		if l.code() != code {
			t.Errorf("a client that %s: closed with %v, want %d", what, l.end, code)
		}
		if took := time.Since(start); a.fakeTime && took > within {
			t.Errorf("a client that %s was cut off after %v, want %v", what, took, within)
		}
	}
	ends("says no hello", read(open(), nil), noHello, 5*time.Second+50*time.Millisecond)

	x := a.intrude(a.mallory, a.attacked)
	w, err := x.conn.Writer(t.Context(), websocket.MessageBinary)
	if err == nil {
		_, err = w.Write(make([]byte, 100))
	}
	if err != nil {
		t.Fatal(err)
	}
	// The answer to the first ping comes before the rest of the message, and only then does its time run.
	ends("does not end a message", x.line, malformed, 21*time.Second)

	// These read nothing, so the server has to notice by itself that they are too slow, and the check after the attack sees
	// that nothing of them is left. One of them goes on sending, and gets at most what the limits let through.
	for _, talks := range []bool{false, true} {
		conn := open()
		if err := conn.Write(t.Context(), websocket.MessageBinary, helloMessage); err != nil {
			t.Fatal(err)
		}
		x.study(f)
		for range 120 {
			if talks {
				ctx, cancel := writeLimit(t)
				_ = conn.Write(ctx, websocket.MessageBinary, hostile.Encode(f.Plausible("ping")))
				cancel()
			}
			time.Sleep(200 * time.Millisecond)
		}
		if a.fakeTime { // On a real network the first views fit into the buffers, so it takes longer than anybody wants to wait.
			l := read(conn, nil)
			a.eventually("the end of a client that reads nothing", l.ended)
			if code := l.code(); code != tooSlow && code != -1 {
				t.Errorf("a client that reads nothing: closed with %v", l.end)
			}
		}
		_ = conn.CloseNow()
	}
}

// After a player has resigned, the seat can do nothing any more, whatever it sends.
func TestHostileClientWhoResigned(t *testing.T) {
	inArena(t, func(t *testing.T, a *arena) {
		f := hostile.NewForger(1, hostile.Known{})
		x := a.intrude(a.mallory, a.attacked)
		x.study(f)
		afterwards := slices.DeleteFunc(hostile.Kinds(), func(kind string) bool { return !strings.HasPrefix(kind, "command.") })
		x.say(hostile.Encode(f.Plausible("command.resign")))
		for range 30 {
			x.say(f.Random(afterwards).Data())
		}
		a.eventually("the end of the game", x.ended)
		if x.code() != gameOver {
			t.Errorf("closed with %v, want %d", x.end, gameOver)
		}
		a.eventually("the database to know", func() bool {
			m, err := a.data.Match(t.Context(), a.attacked.ID)
			if err != nil {
				t.Fatal(err)
			}
			seat, _ := m.SeatOf(a.mallory.user)
			return seat.Elimination == "resigned"
		})
		if status, body, _ := a.request(a.mallory, http.MethodPost, "/api/matches/"+string(a.attacked.ID)+"/ticket"); status != http.StatusConflict || body != `{"error":"eliminated"}` {
			t.Errorf("a ticket after the end: %d %s", status, body)
		}
	})
}

// tells holds the commands after which a player is meant to learn what was hidden before, which the paired matches below
// differ in. TestHostilePlayerLearnsNothing in sim/state says why for each.
var tells = []string{"command.declare_war", "command.propose_treaty", "command.break_treaty"}

// Two matches are the same but for what a rival does in secret, and mallory sits in both and sends the same to both at the
// same time. Nothing that comes back over the socket may differ. TestHostilePlayerLearnsNothing does this for many more
// matches and secrets, but without the gateway: its own answers, chat, previews and limits are only here.
func TestHostileSeatLearnsNothingOverTheSocket(t *testing.T) {
	if realClock() {
		t.Skip("the two matches run in step only if time is not real")
	}
	seeds, err := hostile.Seeds(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			inEmptyArena(t, func(t *testing.T, a *arena) { learnNothing(t, a, seed) })
		})
	}
}

func learnNothing(t *testing.T, a *arena, seed uint64) {
	alice, bob, carol := a.player("alice"), a.player("bob"), a.player("carol")
	a.mallory = a.player("mallory")
	nations := []string{"ming_china", "venice", "mughal_empire"}
	// The rival is alice in the match in which nothing happens, and bob in the other one.
	quiet, busy := a.together(func() (quiet, busy store.Match) {
		return a.startAs(nations, []*player{alice, a.mallory, carol}), a.startAs(nations, []*player{bob, a.mallory, carol})
	})
	f, rival := hostile.NewForger(seed, hostile.Known{}), a.open(bob, busy.ID)
	a.recruit(f, bob, busy, rival)
	lines := [2]*line{a.open(a.mallory, quiet.ID), a.open(a.mallory, busy.ID)}

	f.Learn(hostile.Study(a.set, lines[0].snapshot(), rival.snapshot()))
	kinds := slices.DeleteFunc(hostile.Kinds(), func(kind string) bool {
		return kind == "hello" || kind == "command.resign" || slices.Contains(tells, kind)
	})
	home := rival.snapshot().GetEconomy().GetProvinces()[0].GetProvince()
	secret := func(intention *pb.Command) *pb.ClientMessage {
		intention.ClientCommandId = f.CommandID()
		return &pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: intention}}
	}
	chat := func(m *pb.SendChat) *pb.ClientMessage {
		return &pb.ClientMessage{Message: &pb.ClientMessage_SendChat{SendChat: m}}
	}
	secrets := map[int]*pb.ClientMessage{
		10: secret(&pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{Province: home, Artisans: 1}}}),
		30: secret(&pb.Command{Intention: &pb.Command_SetReserve{SetReserve: &pb.SetReserve{Good: "grain", Amount: 5000}}}),
		40: secret(&pb.Command{Intention: &pb.Command_PostOffer{PostOffer: &pb.PostOffer{
			Side: pb.OfferSide_OFFER_SIDE_BUY, Good: "grain", Quantity: 1000, Price: 1, Partners: []string{nations[2]},
		}}}),
		50: chat(&pb.SendChat{Nonce: 1, Recipient: nations[2], Body: "Venice must not know."}),
		60: {Message: &pb.ClientMessage_MuteNation{MuteNation: &pb.MuteNation{Nonce: 2, Nation: nations[1], Muted: true}}},
	}
	for i := range 700 { // More than two minutes of the match.
		if m := secrets[i]; m != nil {
			rival.say(hostile.Encode(m))
		}
		switch i {
		case 200: // Offline, and back.
			rival.hangUp()
		case 400:
			rival = a.open(bob, busy.ID)
			f.Learn(hostile.Study(a.set, lines[0].snapshot(), rival.snapshot()))
		}
		c := f.Random(kinds)
		for mustClose(c) {
			c = f.Random(kinds)
		}
		data := c.Data()
		lines[0].say(data)
		lines[1].say(data)
		time.Sleep(200 * time.Millisecond)
	}
	a.settle()

	for i, l := range lines {
		if l.ended() {
			t.Fatalf("mallory was cut off in match %d: %v", i, l.end)
		}
		l.hangUp()
	}
	if difference := differs(lines[0], lines[1]); difference != "" {
		t.Errorf("mallory can tell the matches apart: %s", difference)
	}
	t.Logf("%d views and %d other messages were compared", len(lines[0].views), len(lines[0].other))
	if len(lines[0].views) < 600 || len(lines[0].other) < 500 {
		t.Error("that is too little to prove anything")
	}
	// The rival sees what it did, so the matches do differ, and differs notices.
	quietly := a.open(alice, quiet.ID)
	loudly := a.open(bob, busy.ID)
	quietly.hangUp()
	loudly.hangUp()
	if differs(quietly, loudly) == "" {
		t.Error("the rival did nothing in secret")
	}
	rival.hangUp()
	if trouble := a.trouble(); trouble != "" {
		t.Errorf("the log tells of errors:\n%s", trouble)
	}
}

// differs compares what came on two lines, and returns the first difference. The order counts among views and among messages
// of one kind, but not between them: which goroutine of the server is first is luck. The times of chat messages only have to
// be close to each other, see [withoutChatTimes].
func differs(a, b *line) string {
	list := func(l *line) map[string][]*pb.ServerMessage {
		by := map[string][]*pb.ServerMessage{"view": l.views}
		for _, m := range l.other {
			kind := fmt.Sprintf("%T", m.GetMessage())
			by[kind] = append(by[kind], m)
		}
		return by
	}
	first, second := list(a), list(b)
	for kind := range second {
		if len(first[kind]) == 0 && len(second[kind]) > 0 {
			return "only one has " + kind
		}
	}
	for kind, messages := range first {
		if len(messages) != len(second[kind]) {
			return fmt.Sprintf("%d and %d of %s", len(messages), len(second[kind]), kind)
		}
		for i, m := range messages {
			other := second[kind][i]
			one, times := withoutChatTimes(m)
			two, otherTimes := withoutChatTimes(other)
			if !proto.Equal(one, two) || !slices.EqualFunc(times, otherTimes, closeTogether) {
				return fmt.Sprintf("%s %d is %.1000v and %.1000v", kind, i, m, other)
			}
		}
	}
	return ""
}

// withoutChatTimes returns a message without the times at which chat was sent, and those times. The database sets them, and its
// clock is a real one, so a second may begin between two messages that a test sends one right after the other.
func withoutChatTimes(m *pb.ServerMessage) (*pb.ServerMessage, []int64) {
	if m.GetChatMessage() == nil && m.GetChatHistory() == nil {
		return m, nil
	}
	m = proto.CloneOf(m)
	chat := m.GetChatHistory().GetMessages()
	if said := m.GetChatMessage(); said != nil {
		chat = []*pb.ChatMessage{said}
	}
	times := make([]int64, len(chat))
	for i, said := range chat {
		times[i], said.SentAt = said.GetSentAt(), 0
	}
	return m, times
}

// closeTogether reports whether two chat messages have a time, and were sent within the time that a test may take to do so.
func closeTogether(a, b int64) bool {
	return a > 0 && b > 0 && max(a, b)-min(a, b) <= int64(arenaTime/time.Second)
}

func TestDiffersIgnoresOnlyWhenChatWasSent(t *testing.T) {
	t.Parallel()
	const now = 1_798_587_873
	said := func(change func(*pb.ChatMessage)) *pb.ChatMessage {
		m := &pb.ChatMessage{Sender: "venice", Recipient: "england", Body: "hello", SentAt: now}
		change(m)
		return m
	}
	live := func(m *pb.ChatMessage) *pb.ServerMessage {
		return &pb.ServerMessage{Message: &pb.ServerMessage_ChatMessage{ChatMessage: m}}
	}
	history := func(muted string, messages ...*pb.ChatMessage) *pb.ServerMessage {
		return &pb.ServerMessage{Message: &pb.ServerMessage_ChatHistory{ChatHistory: &pb.ChatHistory{Messages: messages, Muted: []string{muted}}}}
	}
	same := func(*pb.ChatMessage) {}
	at := func(when int64) func(*pb.ChatMessage) { return func(m *pb.ChatMessage) { m.SentAt = when } }
	for name, test := range map[string]struct {
		change func(*pb.ChatMessage)
		differ bool
	}{
		"the same":             {same, false},
		"a second later":       {at(now + 1), false},
		"a second earlier":     {at(now - 1), false},
		"much later":           {at(now + 3600), true},
		"much earlier":         {at(now - 3600), true},
		"without a time":       {at(0), true},
		"from another sender":  {func(m *pb.ChatMessage) { m.Sender = "ming_china" }, true},
		"for another nation":   {func(m *pb.ChatMessage) { m.Recipient = "" }, true},
		"with another text":    {func(m *pb.ChatMessage) { m.Body = "hello!" }, true},
		"later, another text":  {func(m *pb.ChatMessage) { m.SentAt, m.Body = now+1, "hello!" }, true},
		"later, for everybody": {func(m *pb.ChatMessage) { m.SentAt, m.Recipient = now+1, "" }, true},
	} {
		for what, pair := range map[string][2]*pb.ServerMessage{
			"a message": {live(said(same)), live(said(test.change))},
			"a history": {history("spain", said(same), said(same)), history("spain", said(same), said(test.change))},
		} {
			sent := proto.CloneOf(pair[1])
			for _, order := range [][2]int{{0, 1}, {1, 0}} {
				a, b := &line{other: []*pb.ServerMessage{pair[order[0]]}}, &line{other: []*pb.ServerMessage{pair[order[1]]}}
				if difference := differs(a, b); (difference != "") != test.differ {
					t.Errorf("%s that is %s: %q", what, name, difference)
				}
			}
			if !proto.Equal(pair[1], sent) {
				t.Errorf("%s that is %s was changed to %v", what, name, pair[1])
			}
		}
	}

	got := func(messages ...*pb.ServerMessage) *line { return &line{other: messages} }
	for name, pair := range map[string][2]*line{
		"no time in either":    {got(live(said(at(0)))), got(live(said(at(0))))},
		"one message is gone":  {got(live(said(same)), live(said(same))), got(live(said(same)))},
		"a shorter history":    {got(history("spain", said(same), said(same))), got(history("spain", said(same)))},
		"another nation muted": {got(history("spain", said(same))), got(history("mali", said(same)))},
	} {
		if differs(pair[0], pair[1]) == "" {
			t.Errorf("%s: no difference", name)
		}
	}
}
