package anticheat

import (
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/store/storetest"
)

// table is a match in the database with 16 seats that players control, and its command log.
type table struct {
	t     *testing.T
	pool  *pgxpool.Pool
	store *store.Store
	id    store.MatchID
	seats []store.Seat
	seq   int
}

func newTable(t *testing.T) *table {
	t.Helper()
	pool := storetest.New(t)
	x := &table{t: t, pool: pool, store: store.New(pool)}
	if err := pool.QueryRow(t.Context(), `
		INSERT INTO matches (name, status, ruleset_version, content_hash, seed)
		VALUES ('A match', 'running', '1', 'x', 'sixteen byte seed') RETURNING id`).Scan(&x.id); err != nil {
		t.Fatal(err)
	}
	for no := 1; no <= kernel.MaxSeats; no++ {
		s := store.Seat{No: no, Controller: store.ControllerHuman}
		if err := pool.QueryRow(t.Context(), `
			WITH u AS (INSERT INTO users DEFAULT VALUES RETURNING id)
			INSERT INTO match_seats (match_id, seat_no, user_id, controller, joined_at)
			SELECT $1, $2, id, 'human', now() - interval '100 days' FROM u RETURNING user_id`, x.id, no).Scan(&s.User); err != nil {
			t.Fatal(err)
		}
		x.seats = append(x.seats, s)
	}
	return x
}

// entry is a command, and how long ago it came.
type entry struct {
	seat int
	ago  time.Duration
}

func (x *table) write(source store.Source, list []entry) {
	x.t.Helper()
	now := time.Now()
	if _, err := x.pool.CopyFrom(x.t.Context(), pgx.Identifier{"match_commands"},
		[]string{"match_id", "seq", "tick", "seat_no", "source", "client_command_id", "payload", "ruleset_version", "received_at"},
		pgx.CopyFromSlice(len(list), func(i int) ([]any, error) {
			x.seq++
			id := store.CommandID{0: byte(x.seq >> 24), 1: byte(x.seq >> 16), 2: byte(x.seq >> 8), 3: byte(x.seq)} //nolint:gosec // Its bytes.
			return []any{string(x.id), x.seq, x.seq, list[i].seat, string(source), id.String(), []byte{}, "1", now.Add(-list[i].ago)}, nil
		})); err != nil {
		x.t.Fatal(err)
	}
}

// commands returns those of a seat from some time ago until another, with a pause after each.
func commands(seat int, from, to time.Duration, pause func() time.Duration) (list []entry) {
	for ago := from; ago >= to; ago -= pause() {
		list = append(list, entry{seat, ago})
	}
	return list
}

// The fixtures of the two signals that come from the command log, with the real query: what raises each, and the nearest thing
// that does not.
func TestSignalsFromTheLog(t *testing.T) {
	t.Parallel()
	x := newTable(t)
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // A test must be repeatable.
	every := func(d time.Duration, spread float64) func() time.Duration {
		return func() time.Duration { return time.Duration(float64(d) * (1 + spread*(2*random.Float64()-1))) }
	}
	const day = 24 * time.Hour
	var list []entry
	add := func(more []entry) { list = append(list, more...) }

	add(commands(1, 30*time.Minute, 0, every(5*time.Second, 0.05)))     // A script.
	add(commands(2, 30*time.Minute, 0, every(5*time.Second, 0.6)))      // A player who is busy, with pauses from 2 to 8 seconds.
	add(commands(3, 90*time.Second, 0, every(300*time.Millisecond, 0))) // Many quick clicks are one action each time.
	add(commands(4, 73*time.Hour, 0, every(time.Hour, 0.9)))            // Never more than 2 hours away.
	for d := range 4 {                                                  // Sleeps for 6 hours a night, and is there all the rest of the time.
		add(commands(5, time.Duration(d+1)*day-6*time.Hour, time.Duration(d)*day, every(40*time.Minute, 0.9)))
	}
	add(commands(6, 70*time.Hour, 0, every(time.Hour, 0.5))) // Began less than 3 hours after the window did, which is close enough.
	add(commands(7, 60*time.Hour, 0, every(time.Hour, 0.5))) // Began 12 hours too late.
	x.write(store.SourceWeb, list)
	robot := func(seat int) (list []entry) { return commands(seat, 73*time.Hour, 0, every(4*time.Minute, 0)) }
	x.write(store.SourceMCP, robot(8)) // Agents may do that, and so may a caretaker.
	x.write(store.SourceBot, robot(9))
	x.write(store.SourceWeb, robot(10)) // Somebody else had the seat until just now.
	if _, err := x.pool.Exec(t.Context(), "UPDATE match_seats SET joined_at = now() WHERE seat_no = 10"); err != nil {
		t.Fatal(err)
	}
	x.write(store.SourceWeb, robot(11)) // A bot has it now.
	if _, err := x.pool.Exec(t.Context(), "UPDATE match_seats SET user_id = NULL, controller = 'bot', bot_level = 'easy' WHERE seat_no = 11"); err != nil {
		t.Fatal(err)
	}
	x.write(store.SourceWeb, robot(12)) // Both at once.

	r := New(Config{Store: x.store})
	r.look(t.Context(), x.id)
	got := map[string]bool{}
	for _, s := range r.pending {
		for _, seat := range x.seats {
			if seat.User == s.User {
				got[s.Kind+" "+strconv.Itoa(seat.No)] = true
			}
		}
		t.Logf("%s %s", s.Kind, s.Evidence)
	}
	expected := []string{ConstantPace + " 1", NoRest + " 4", NoRest + " 6", ConstantPace + " 12", NoRest + " 12"}
	for _, e := range expected {
		if !got[e] {
			t.Errorf("no signal: %s", e)
		}
	}
	if len(got) != len(expected) || len(r.pending) != len(expected) {
		t.Errorf("signals %v", got)
	}
	r.save(t.Context())
	var n int
	if err := x.pool.QueryRow(t.Context(), "SELECT count(*) FROM cheat_signals WHERE match_id = $1", x.id).Scan(&n); err != nil || n != len(expected) {
		t.Errorf("%d signals in the database, %v", n, err)
	}
}
