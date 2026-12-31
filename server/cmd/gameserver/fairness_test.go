package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
	"github.com/dobizz/imperyalismo/server/internal/lobby"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/state"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// everythingSold is a catalogue with all that a player can pay for but the agent add-on, whose time the test must choose.
const everythingSold = `{"products": [
	{"key": "premium", "title": "Premium", "price": {"minor": 699, "currency": "USD"}, "period": {"days": 30},
		"grants": [{"key": "nation_pick"}, {"key": "infinite_match"}], "providers": {"prepaid": ""}},
	{"key": "flag", "title": "Flag", "price": {"minor": 99, "currency": "USD"},
		"grants": [{"key": "cosmetic", "item": "flag"}], "providers": {"prepaid": ""}}]}`

// bank is a made-up provider that can also take a payment back.
type bank struct {
	*billingtest.Prepaid
	refunded map[billing.Ref]bool
}

func (b *bank) Read(ctx context.Context, ref billing.Ref) (billing.State, error) {
	state, err := b.Prepaid.Read(ctx, ref)
	if b.refunded[ref] {
		state.Reversal = billing.Refunded
	}
	return state, err
}

// till sells to the players of an arena, at its time.
type till struct {
	*arena
	sales *billing.Service
	bank  *bank
}

func (a *arena) till() till {
	a.t.Helper()
	catalogue, err := billing.ReadCatalogue(strings.NewReader(everythingSold))
	if err != nil {
		a.t.Fatal(err)
	}
	b := &bank{billingtest.NewPrepaid(), map[billing.Ref]bool{}}
	sales, err := billing.NewService(billing.Config{
		Store: a.data, Catalogue: catalogue, Providers: []billing.Provider{b}, PublicURL: "https://play.example",
		Logger: slog.New(slog.DiscardHandler), Now: time.Now,
	})
	if err != nil {
		a.t.Fatal(err)
	}
	return till{a, sales, b}
}

// buy pays for a product at the given time, and returns what a refund needs.
func (s till) buy(p *player, product string, at time.Time) billing.Ref {
	s.t.Helper()
	if _, err := s.sales.Start(s.t.Context(), p.user, s.bank.Name(), product); err != nil {
		s.t.Fatal(err)
	}
	var ref billing.Ref
	if err := s.app.db.QueryRow(s.t.Context(), `SELECT provider_ref FROM checkouts WHERE user_id = $1 AND product_key = $2
		ORDER BY created_at DESC, id DESC LIMIT 1`, p.user, product).Scan(&ref.ID); err != nil {
		s.t.Fatal(err)
	}
	s.bank.Do(ref, billingtest.Pay, at)
	s.notify(ref)
	return ref
}

func (s till) refund(ref billing.Ref) {
	s.t.Helper()
	s.bank.refunded[ref] = true
	s.notify(ref)
}

func (s till) notify(ref billing.Ref) {
	s.t.Helper()
	header, body := s.bank.Notification(ref, billingtest.Pay)
	if err := s.sales.Notify(s.t.Context(), s.bank.Name(), header, body); err != nil {
		s.t.Fatal(err)
	}
}

// has checks what a player has paid for now.
func (s till) has(p *player, when string, want ...billing.Key) {
	s.t.Helper()
	for _, key := range []billing.Key{billing.NationPick, billing.InfiniteMatch, billing.MCPAccess, billing.Cosmetic} {
		has, err := billing.NewEntitlements(s.data).Has(s.t.Context(), p.user, key, time.Now())
		if err != nil || has != slices.Contains(want, key) {
			s.t.Errorf("%s: %s has %s: %t, %v", when, p.name, key, has, err)
		}
	}
}

// TestAPaidSeatPlaysTheSameMatch is the check of task P11-07. The whole server runs two matches with the same seed, side by
// side, from the lobby to the results. In one the host has paid for everything there is, in the other for nothing. In both all
// players send the same at the same time. While they play, what the first host has paid for is refunded, ends and is bought
// again. The state, the commands in the log, everything that comes over the sockets and the results must be the same.
//
// A nation is the one thing that payment may change, so both hosts have the same: one picked it, as premium allows, and the
// other one gets it as if by luck. No bots play, because each plays with luck of its own, whoever has paid.
func TestAPaidSeatPlaysTheSameMatch(t *testing.T) {
	if realClock() {
		t.Skip("the two matches run in step only if time is not real")
	}
	inEmptyArena(t, playPaidAndUnpaid)
}

func playPaidAndUnpaid(t *testing.T, a *arena) {
	const (
		lastTick = 5 * int64(kernel.Economy) // An hour of the match would take minutes.
		nation   = "ming_china"
	)
	payer, miser, carol, dora := a.player("payer"), a.player("miser"), a.player("carol"), a.player("dora")
	shop := a.till()
	premium := shop.buy(payer, "premium", time.Now())
	agentEnds := time.Now().Add(2 * time.Minute)
	// Sold, a period would last a month from now. An operator can give a shorter one.
	if err := billing.NewEntitlements(a.data).Grant(t.Context(), payer.user, billing.MCPAccess, "test", time.Now(), 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	flag := shop.buy(payer, "flag", time.Now())
	shop.has(payer, "before the match", billing.NationPick, billing.InfiniteMatch, billing.MCPAccess, billing.Cosmetic)

	start := func(host *player, pick func(*lobby.Lobby, store.Match)) store.Match {
		return a.startWith(func(rooms *lobby.Lobby, m store.Match) {
			pick(rooms, m)
			a.reserve(m, carol, "venice") // The nation of dora is drawn.
			if _, err := a.app.db.Exec(t.Context(), "UPDATE matches SET end_tick = $2 WHERE id = $1", m.ID, lastTick); err != nil {
				t.Fatal(err)
			}
		}, []*player{host, carol, dora})
	}
	paid := start(payer, func(rooms *lobby.Lobby, m store.Match) {
		if _, err := rooms.PickNation(t.Context(), payer.user, string(m.ID), nation); err != nil {
			t.Fatal(err)
		}
	})
	unpaid := start(miser, func(rooms *lobby.Lobby, m store.Match) {
		if _, err := rooms.PickNation(t.Context(), miser.user, string(m.ID), nation); !errors.Is(err, lobby.ErrPremiumRequired) {
			t.Fatalf("a nation without premium: %v", err)
		}
		a.reserve(m, miser, nation)
	})
	matches := [2]store.Match{paid, unpaid}
	for a.running(paid.ID).Tick() == 0 || a.running(paid.ID).Tick() != a.running(unpaid.ID).Tick() {
		time.Sleep(10 * time.Millisecond)
	}
	var lines [3][2]*line // By seat and match.
	for seat, players := range [3][2]*player{{payer, miser}, {carol, carol}, {dora, dora}} {
		for i, p := range players {
			lines[seat][i] = a.open(p, matches[i].ID)
		}
	}

	forger := hostile.NewForger(7, hostile.Known{})
	learn := func() {
		// Both matches get a glance, because it is a visit.
		views := [2]*pb.ViewSnapshot{a.view(payer, paid), a.view(miser, unpaid)}
		forger.Learn(hostile.Study(a.set, views[0], a.view(carol, paid)))
		a.view(carol, unpaid)
	}
	learn()
	kinds := slices.DeleteFunc(hostile.Kinds(), func(kind string) bool { return kind == "hello" || kind == "command.resign" })
	home := a.view(payer, paid).GetEconomy().GetProvinces()[0].GetProvince()
	a.view(miser, unpaid)
	archers := hostile.Encode(&pb.ClientMessage{Message: &pb.ClientMessage_Command{Command: &pb.Command{
		ClientCommandId: forger.CommandID(), Intention: &pb.Command_RecruitUnit{RecruitUnit: &pb.RecruitUnit{Province: home, Unit: "archers"}},
	}}})
	say := func(seat int, data []byte) {
		for _, l := range lines[seat] {
			l.say(data)
			a.settle() // Which of two messages comes first would be luck, and so would whether the server is busy.
		}
	}
	say(0, archers)
	over := func() bool {
		return !slices.ContainsFunc(lines[:], func(l [2]*line) bool { return !l[0].ended() || !l[1].ended() })
	}
	for step := 0; !over(); step++ {
		if step > int(2*lastTick) {
			t.Fatal("the matches do not end")
		}
		switch step {
		case 300:
			shop.refund(premium)
			shop.has(payer, "after a refund", billing.MCPAccess, billing.Cosmetic)
		case 400, 800:
			learn()
		case 700:
			if time.Now().Before(agentEnds) {
				t.Fatal("the agent access is not over yet")
			}
			shop.has(payer, "after the end of a period", billing.Cosmetic)
		case 900:
			shop.buy(payer, "premium", time.Now())
			shop.has(payer, "after buying again", billing.NationPick, billing.InfiniteMatch, billing.Cosmetic)
		case 1100:
			shop.refund(flag)
			shop.has(payer, "after another refund", billing.NationPick, billing.InfiniteMatch)
		}
		for seat := range 2 {
			c := forger.Random(kinds)
			for mustClose(c) {
				c = forger.Random(kinds)
			}
			say(seat, c.Data())
		}
		time.Sleep(200 * time.Millisecond)
	}
	a.settle()
	shop.has(miser, "at the end")

	for seat, l := range lines {
		if l[0].code() != gameOver || l[1].code() != gameOver {
			t.Fatalf("seat %d was cut off: %v and %v", seat+1, l[0].end, l[1].end)
		}
		if difference := differs(l[0], l[1]); difference != "" {
			t.Errorf("seat %d can tell whether the host has paid: %s", seat+1, difference)
		}
		if len(l[0].views) < int(lastTick)*9/10 {
			t.Errorf("seat %d got only %d views", seat+1, len(l[0].views))
		}
	}
	accepted := 0
	for _, m := range lines[0][0].other {
		if m.GetCommandResult().GetCode() == pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED {
			accepted++
		}
	}
	a.compareStored(matches, lastTick)
	t.Logf("%d views and %d other messages of the host were compared, %d commands were accepted", len(lines[0][0].views), len(lines[0][0].other), accepted)
	if accepted < 50 || differs(lines[0][0], lines[1][0]) == "" { // The host and a rival, who do see different things.
		t.Error("that is too little to prove anything")
	}
	if trouble := a.trouble(); trouble != "" {
		t.Errorf("the log tells of errors:\n%s", trouble)
	}
}

// compareStored compares all that the database keeps of two matches that are over, but for who played.
func (a *arena) compareStored(matches [2]store.Match, lastTick int64) {
	t := a.t
	t.Helper()
	type record struct {
		setup    store.MatchToRun
		commands []store.Command
		hashes   []store.StateHash
		end      store.Snapshot
		results  store.Results
	}
	var records [2]record
	for i, m := range matches {
		var r record
		a.eventually("the results", func() bool {
			now, err := a.data.Match(t.Context(), m.ID)
			return err == nil && now.Status == store.StatusFinished
		})
		var errs [5]error
		r.setup, errs[0] = a.data.MatchToRun(t.Context(), m.ID)
		r.commands, errs[1] = a.data.CommandsAfter(t.Context(), m.ID, 0)
		r.hashes, errs[2] = a.data.StateHashesAfter(t.Context(), m.ID, -1)
		r.end, errs[3] = a.data.SnapshotBefore(t.Context(), m.ID, lastTick+1)
		r.results, errs[4] = a.data.Results(t.Context(), m.ID)
		if err := errors.Join(errs[:]...); err != nil {
			t.Fatal(err)
		}
		// What must differ: which match it is, who hosts it, and that one host has picked the nation.
		if seat := r.setup.Seats[0]; seat.User != m.Host || !seat.Picked {
			t.Errorf("the host has %+v", seat)
		}
		r.setup.ID, r.setup.Host, r.setup.Seats[0].User = "", "", ""
		r.setup.CreatedAt, r.setup.FinishedAt = time.Time{}, nil // The clock of the database is a real one.
		records[i] = r
	}
	first, second := records[0], records[1]
	if !reflect.DeepEqual(first.setup, second.setup) {
		t.Errorf("the matches begin differently:\n%+v\n%+v", first.setup, second.setup)
	}
	if !reflect.DeepEqual(first.commands, second.commands) || len(first.commands) == 0 {
		t.Errorf("the logs differ: %d and %d commands", len(first.commands), len(second.commands))
	}
	if !reflect.DeepEqual(first.hashes, second.hashes) || len(first.hashes) != int(lastTick/int64(match.HashEvery)) {
		t.Errorf("the state differs:\n%+v\n%+v", first.hashes, second.hashes)
	}
	if first.end.Tick != lastTick || !bytes.Equal(first.end.State, second.end.State) || !bytes.Equal(first.end.Hash, second.end.Hash) {
		t.Errorf("the last states differ: tick %d with %x and tick %d with %x", first.end.Tick, first.end.Hash, second.end.Tick, second.end.Hash)
	}
	if !reflect.DeepEqual(first.results, second.results) || len(first.results.Ranking) != 3 {
		t.Errorf("the results differ:\n%+v\n%+v", first.results, second.results)
	}
	t.Logf("%d commands, %d hashes, the state of tick %d and the results were compared", len(first.commands), len(first.hashes), first.end.Tick)
}

// aboutPayment finds names that have to do with what a player pays for. That "paid" is not among them is because buildings,
// recruits and treaties of a match are paid for too, with ducats.
var aboutPayment = regexp.MustCompile(`(?i)entitle|premium|subscri|billing|checkout|purchase|cosmetic|sponsor|mcpaccess|mcp_access`)

// What a match gets has no room for what somebody has paid: neither the setup, nor what its host can ask the store for, nor
// the messages of players. A new part of the setup makes this fail until somebody has thought about it.
func TestNothingAboutPaymentReachesAMatch(t *testing.T) {
	t.Parallel()
	for of, want := range map[reflect.Type][]string{
		reflect.TypeFor[match.Setup]():    {"Seed", "Seats", "Days", "EndTick"},
		reflect.TypeFor[state.Config]():   {"Content", "Seed", "Seats", "Days", "EndTick"},
		reflect.TypeFor[kernel.Command](): {"Tick", "Sequence", "Seat", "ID", "Payload"},
		// Agent is for the write to the log alone, which asks whether the player still lets the agent act. It is not stored, and
		// it knows the grant and its scopes, not whether the player has paid for agent access.
		reflect.TypeFor[store.Command]():    {"Sequence", "Tick", "Seat", "Source", "ID", "Payload", "Agent"},
		reflect.TypeFor[store.AgentRight](): {"Grant", "Scopes"},
	} {
		var got []string
		for _, field := range reflect.VisibleFields(of) {
			got = append(got, field.Name)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s has %v, want %v. Payment must not get into a match, see docs/design/monetization.md", of, got, want)
		}
	}
	if seats := reflect.TypeFor[match.Setup]().Field(1).Type; seats != reflect.TypeFor[map[kernel.Seat]string]() {
		t.Errorf("a seat is a %s, want only the key of its nation", seats)
	}

	seen := map[reflect.Type]bool{}
	var walk func(of reflect.Type, where string)
	check := func(name, where string) {
		if aboutPayment.MatchString(name) {
			t.Errorf("%s has %s", where, name)
		}
	}
	walk = func(of reflect.Type, where string) {
		if seen[of] {
			return
		}
		seen[of] = true
		check(of.Name(), where)
		switch of.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			walk(of.Elem(), where)
		case reflect.Map:
			walk(of.Key(), where)
			walk(of.Elem(), where)
		case reflect.Struct:
			for field := range of.Fields() {
				check(field.Name, of.String())
				walk(field.Type, of.String())
			}
		case reflect.Interface:
			for method := range of.Methods() {
				check(method.Name, of.String())
				walk(method.Type, of.String()+"."+method.Name)
			}
		case reflect.Func:
			for in := range of.Ins() {
				walk(in, where)
			}
			for out := range of.Outs() {
				walk(out, where)
			}
		}
	}
	walk(reflect.TypeFor[match.HostConfig](), "the host")
	if !seen[reflect.TypeFor[store.MatchToRun]()] || !seen[reflect.TypeFor[store.Seat]()] || !seen[reflect.TypeFor[match.Setup]()] {
		t.Error("the types of the host were not all looked at")
	}

	messages := map[protoreflect.FullName]bool{}
	var descend func(of protoreflect.MessageDescriptor)
	descend = func(of protoreflect.MessageDescriptor) {
		if messages[of.FullName()] {
			return
		}
		messages[of.FullName()] = true
		check(string(of.Name()), "the protocol")
		for i := range of.Fields().Len() {
			field := of.Fields().Get(i)
			check(string(field.Name()), string(of.FullName()))
			if field.Message() != nil {
				descend(field.Message())
			}
			if field.Enum() != nil {
				for n := range field.Enum().Values().Len() {
					check(string(field.Enum().Values().Get(n).Name()), string(of.FullName()))
				}
			}
		}
	}
	for _, m := range []proto.Message{&pb.ClientMessage{}, &pb.ServerMessage{}} {
		descend(m.ProtoReflect().Descriptor())
	}
	if !messages[(&pb.Command{}).ProtoReflect().Descriptor().FullName()] {
		t.Error("the commands were not looked at")
	}
}
