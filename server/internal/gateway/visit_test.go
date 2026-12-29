package gateway

import (
	"context"
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// fakeVisits keeps the last visits to one match.
type fakeVisits struct {
	ticks   map[store.UserID]int64
	joined  map[store.UserID]int64
	saves   int
	unknown bool // Nobody has a seat in the database.
	readErr error
	saveErr error
}

func (f *fakeStore) LastVisit(_ context.Context, _ store.MatchID, user store.UserID) (store.Visit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.visits.unknown {
		return store.Visit{}, store.ErrNotFound
	}
	return store.Visit{Last: f.visits.ticks[user], Joined: f.visits.joined[user]}, f.visits.readErr
}

func (f *fakeStore) SaveVisit(_ context.Context, _ store.MatchID, user store.UserID, tick int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.visits.saveErr != nil {
		return f.visits.saveErr
	}
	if f.visits.ticks == nil {
		f.visits.ticks = map[store.UserID]int64{}
	}
	f.visits.ticks[user] = max(f.visits.ticks[user], tick)
	f.visits.saves++
	return nil
}

func (s *site) visited() (ticks map[store.UserID]int64, saves int) {
	s.store.set(func() { ticks, saves = maps.Clone(s.store.visits.ticks), s.store.visits.saves })
	return ticks, saves
}

// reports returns the reports that come up to a pong, which follows everything that was sent before.
func (p *player) reports() (list []*pb.AwayReport) {
	p.t.Helper()
	synctest.Wait()
	for range 3 { // The pong may overtake views, but not those of the ticks before.
		p.say(ping(1))
		p.until("a pong", func(m *pb.ServerMessage) bool {
			if r := m.GetAwayReport(); r != nil {
				list = append(list, r)
			}
			return m.GetPong() != nil
		})
		time.Sleep(step)
		synctest.Wait()
	}
	return list
}

const away = time.Duration(match.AwayTicks) * step

func TestAwayReport(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		if got := alice.reports(); len(got) != 0 {
			t.Errorf("a report of a match that has just begun: %v", got)
		}
		_ = alice.conn.CloseNow()
		synctest.Wait()
		left := int64(s.match.Tick())
		if ticks, _ := s.visited(); ticks["alice"] < left-1 || ticks["bob"] != 0 {
			t.Errorf("the visits are %v after alice left at %d", ticks, left)
		}

		time.Sleep(away / 2)
		alice, _ = s.join("alice")
		if got := alice.reports(); len(got) != 0 {
			t.Errorf("a report of a short time: %v", got)
		}
		_ = alice.conn.CloseNow()
		synctest.Wait()
		before, _ := s.visited()

		time.Sleep(away + step)
		alice, _ = s.join("alice")
		first := alice.reports()
		if len(first) != 1 || first[0].GetAgain() || int64(first[0].GetLastVisitTick()) != before["alice"] {
			t.Fatalf("after a long time: %v, want one report since %d", first, before["alice"])
		}
		_ = alice.conn.CloseNow()
		alice, _ = s.join("alice")
		second := alice.reports()
		if len(second) != 1 || !second[0].GetAgain() || second[0].GetToTick() != first[0].GetToTick() {
			t.Errorf("in the same visit: %v", second)
		}
		_ = alice.conn.CloseNow()
	})
}

// A visit is noted now and then, so that a crash loses little, and once at the end of the server.
func TestVisitIsKept(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		go func() { // Take the views, so that she keeps up.
			for {
				if _, _, err := alice.conn.Read(context.Background()); err != nil {
					return
				}
			}
		}()
		time.Sleep(3*visitEvery + time.Second)
		synctest.Wait()
		if ticks, saves := s.visited(); saves != 4 || ticks["alice"] < int64(3*visitEvery/step)-2 {
			t.Errorf("%d notes up to %v after three minutes", saves, ticks)
		}
		s.stop()
		if ticks, saves := s.visited(); saves != 5 || ticks["alice"] < int64(s.match.Tick()) {
			t.Errorf("%d notes up to %v after the end at %d", saves, ticks, s.match.Tick())
		}
	})
}

// Without the last visit there is no report, and so nothing may be noted that would hide what is still to be told.
func TestVisitWithoutADatabase(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		time.Sleep(away + step)
		s.store.set(func() { s.store.visits.readErr = errDatabase })
		alice, _ := s.join("alice")
		if got := alice.reports(); len(got) != 0 {
			t.Errorf("reports %v without a database", got)
		}
		if _, saves := s.visited(); saves != 0 {
			t.Error("a visit was noted before its report")
		}
		s.store.set(func() { s.store.visits.readErr, s.store.visits.saveErr = nil, errDatabase })
		for range int(visitRetry / time.Second) {
			time.Sleep(time.Second / 2)
			if alice.reports() != nil {
				break
			}
		}
		_ = alice.conn.CloseNow()
		synctest.Wait()
		// The match remembers the report, although the visit could not be saved.
		alice, _ = s.join("alice")
		if got := alice.reports(); len(got) != 1 || !got[0].GetAgain() {
			t.Errorf("after a visit that was not saved: %v", got)
		}
		_ = alice.conn.CloseNow()
		if log := s.logs.String(); !strings.Contains(log, "no report of the time away") || !strings.Contains(log, "visit not saved") ||
			strings.Contains(log, "alice") {
			t.Errorf("log: %s", log)
		}
	})
}

func TestVisitEndsWithTheSocket(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		s.store.set(func() { s.store.visits.unknown = true })
		alice, _ := s.join("alice") // Her seat is about to be lost.
		if got := alice.reports(); len(got) != 0 {
			t.Errorf("reports %v without a seat", got)
		}
		_ = alice.conn.CloseNow()
		s.store.set(func() { s.store.visits.unknown, s.store.visits.readErr = false, errDatabase })
		bob, _ := s.join("bob")
		_ = bob.reports()
		_ = bob.conn.CloseNow() // While it waits to try again.
		synctest.Wait()
		if _, saves := s.visited(); saves != 0 {
			t.Errorf("%d visits were noted", saves)
		}
	})
}

func TestFollowWaitsForAView(t *testing.T) {
	o := newOutbox()
	report, second, view := &pb.ServerMessage{}, &pb.ServerMessage{}, &pb.ServerMessage{}
	o.follow(report)
	if o.take() != nil {
		t.Error("it came before the first view")
	}
	o.show(view)
	o.follow(second)
	for i, want := range []*pb.ServerMessage{view, report, second} {
		if got := o.take(); got != want {
			t.Errorf("message %d is out of order", i)
		}
	}
}

// Nobody hears that somebody else comes, stays or goes: what the others get is what they would get anyway.
func TestNobodyHearsOfAVisit(t *testing.T) {
	inBubble(t, func(t *testing.T, s *site) {
		alice, _ := s.join("alice")
		quiet := func(when string) {
			t.Helper()
			for range 5 {
				m := alice.next()
				if d := m.GetViewDelta(); !proto.Equal(d, &pb.ViewDelta{Sequence: d.GetSequence(), Tick: d.GetTick()}) || d == nil {
					t.Errorf("%s: %v", when, m)
				}
			}
		}
		quiet("alone")
		bob, _ := s.join("bob")
		quiet("bob has come")
		_ = bob.conn.CloseNow()
		quiet("bob has gone")
	})
}
