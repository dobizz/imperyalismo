package kernel

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// register is a world of one number per seat. Its commands are the texts "<seat>+<amount>".
type register struct {
	sums [MaxSeats + 1]int
	log  []string
}

type addition struct{ target, amount int }

var errRegister = errors.New("register is broken")

func registerRules() Rules[*register, addition] {
	return Rules[*register, addition]{
		Decode: func(payload []byte) (a addition, err error) {
			if _, err = fmt.Sscanf(string(payload), "%d+%d", &a.target, &a.amount); err != nil {
				return a, err
			}
			if a.amount < 1 || a.amount > 1000 {
				return a, errors.New("amount out of range")
			}
			return a, nil
		},
		Owns: func(_ *register, seat Seat, a addition) bool { return a.target == int(seat) },
		Apply: func(w *register, tick Tick, _ *Stream, seat Seat, a addition) (Result, error) {
			switch a.amount {
			case 666:
				return Waiting, nil
			case 999:
				return Accepted, errRegister
			}
			w.sums[a.target] += a.amount
			w.log = append(w.log, fmt.Sprintf("%d:%d+%d", tick, seat, a.amount))
			return Accepted, nil
		},
	}
}

func (w *register) State(c *Coder) {
	for i := range w.sums {
		CodeInt(c, &w.sums[i])
	}
	CodeList(c, &w.log, (*Coder).Text)
}

type testQueue = Queue[*register, addition]

func newQueue(t testing.TB) (*testQueue, *Loop[*register]) {
	t.Helper()
	queue, err := NewQueue(registerRules())
	if err != nil {
		t.Fatal(err)
	}
	loop, err := NewLoop(testSeed(), &register{}, queue.System())
	if err != nil {
		t.Fatal(err)
	}
	return queue, loop
}

func testID(n int) (id CommandID) {
	copy(id[:], strconv.Itoa(n))
	return id
}

func submit(t testing.TB, queue *testQueue, seat Seat, id int, payload string) Receipt {
	t.Helper()
	receipt, err := queue.Submit(seat, testID(id), []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestCommandsRunInOrder(t *testing.T) {
	t.Parallel()
	queue, loop := newQueue(t)
	step(t, loop, 10)
	for i, want := range []Receipt{{Waiting, 12, 1}, {Waiting, 12, 2}} {
		seat := Seat(2 - i) //nolint:gosec // 2 or 1.
		if got := submit(t, queue, seat, i, fmt.Sprintf("%d+%d", seat, i+1)); got != want {
			t.Errorf("receipt = %+v, want %+v", got, want)
		}
	}
	// The log can move a command to a later tick, so a high sequence can run before a low one.
	for _, c := range []Command{{Tick: 14, Sequence: 5}, {Tick: 13, Sequence: 6}, {Tick: 12, Sequence: 7}, {Tick: 13, Sequence: 9}} {
		c.Seat, c.ID, c.Payload = 3, testID(int(c.Sequence)), fmt.Appendf(nil, "3+%d", c.Sequence)
		if err := queue.Enqueue(c); err != nil {
			t.Fatal(err)
		}
	}
	step(t, loop, 1)
	if len(loop.World().log) != 0 || len(queue.Outcomes()) != 0 {
		t.Error("a command ran less than two ticks ahead")
	}
	step(t, loop, 1)
	outcomes := queue.Outcomes()
	step(t, loop, 3)
	if want := []string{"12:2+1", "12:1+2", "12:3+7", "13:3+6", "13:3+9", "14:3+5"}; !slices.Equal(loop.World().log, want) {
		t.Errorf("ran %v, want %v", loop.World().log, want)
	}
	if want := []Outcome{{2, testID(0), 1, Accepted}, {1, testID(1), 2, Accepted}, {3, testID(7), 7, Accepted}}; !slices.Equal(outcomes, want) {
		t.Errorf("outcomes = %v, want %v", outcomes, want)
	}
	if len(queue.Outcomes()) != 0 {
		t.Error("outcomes were reported twice")
	}
	if got := submit(t, queue, 1, 100, "1+1"); got != (Receipt{Waiting, 17, 10}) {
		t.Errorf("receipt after the log = %+v", got)
	}
}

func TestCommandResults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, payload string
		want          Result
	}{
		{"valid", "1+1000", Accepted},
		{"negative amount", "1+-1", Malformed},
		{"huge amount", "1+1001", Malformed},
		{"beyond 64 bits", "1+99999999999999999999", Malformed},
		{"empty", "", Malformed},
		{"noise", "\x00\xff", Malformed},
		{"foreign target", "2+5", InvalidTarget},
		{"missing target", "99+5", InvalidTarget},
	}
	for _, tt := range tests {
		queue, loop := newQueue(t)
		submit(t, queue, 1, 1, tt.payload)
		step(t, loop, 2)
		if got := queue.Outcomes(); len(got) != 1 || got[0].Result != tt.want {
			t.Errorf("%s: outcomes = %v, want %d", tt.name, got, tt.want)
		}
		if changed := loop.World().sums != (register{}).sums; changed != (tt.want == Accepted) {
			t.Errorf("%s: the world changed: %v", tt.name, changed)
		}
		if got := submit(t, queue, 1, 1, "1+1"); got != (Receipt{Result: tt.want}) {
			t.Errorf("%s: a repeat got %+v", tt.name, got)
		}
	}
}

func TestRepeatedCommandRunsOnce(t *testing.T) {
	t.Parallel()
	queue, loop := newQueue(t)
	first := submit(t, queue, 1, 7, "1+5")
	if again := submit(t, queue, 1, 7, "1+900"); again != first {
		t.Errorf("a repeat got %+v, the first %+v", again, first)
	}
	if other := submit(t, queue, 2, 7, "2+5"); other.Sequence != 2 {
		t.Errorf("the ID of another seat counted as a repeat: %+v", other)
	}
	step(t, loop, 2)
	submit(t, queue, 1, 7, "1+900")
	step(t, loop, 5)
	if sums := loop.World().sums; sums[1] != 5 || sums[2] != 5 {
		t.Errorf("sums = %v, want 5 for both seats", sums)
	}
}

func TestQueueMemoryIsBounded(t *testing.T) {
	t.Parallel()
	queue, loop := newQueue(t)
	if got := submit(t, queue, 1, 0, strings.Repeat("9", MaxPayload+1)); got.Result != Malformed {
		t.Errorf("a payload that is too large got %+v", got)
	}
	id := 0
	for range MaxWaiting {
		submit(t, queue, 1, id, "1+1")
		id++
	}
	if got := submit(t, queue, 1, id, "1+1"); got != (Receipt{Result: RateLimited}) {
		t.Errorf("a command too many got %+v", got)
	}
	if got := submit(t, queue, 2, id, "2+1"); got.Result != Waiting {
		t.Errorf("one seat used up the queue for another: %+v", got)
	}
	step(t, loop, 2)
	for id < MaxRemembered+10 {
		submit(t, queue, 1, id, "1+1")
		id++
		step(t, loop, 2)
	}
	if got := len(queue.results[0]); got != MaxRemembered {
		t.Errorf("%d results are kept, want %d", got, MaxRemembered)
	}
	if got := submit(t, queue, 1, 10, "1+1"); got.Result != Accepted {
		t.Errorf("a result that should be kept is gone: %+v", got)
	}
	if got := submit(t, queue, 1, 9, "1+1"); got.Result != Waiting {
		t.Errorf("the oldest result should be gone: %+v", got)
	}
}

// A command log that forgets old commands takes an ID again that the results have forgotten. A replay from a snapshot in
// which they had not yet must go the same way.
func TestReplayOfAnIDThatWasForgotten(t *testing.T) {
	t.Parallel()
	live, liveLoop := newQueue(t)
	submit(t, live, 1, 0, "1+1")
	step(t, liveLoop, 2)
	old, err := EncodeState(liveLoop)
	if err != nil {
		t.Fatal(err)
	}
	var log []Command
	for n := range MaxRemembered + 1 {
		id := (n + 1) % (MaxRemembered + 1) // The last one is the first again.
		receipt := submit(t, live, 1, id, "1+1")
		if receipt.Result != Waiting {
			t.Fatalf("command %d got %+v", n, receipt)
		}
		log = append(log, Command{receipt.Tick, receipt.Sequence, 1, testID(id), []byte("1+1")})
		step(t, liveLoop, 2)
	}
	replay, err := NewQueue(registerRules())
	if err != nil {
		t.Fatal(err)
	}
	loop, err := DecodeState(old, &register{}, replay.System())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range log {
		if err := replay.Enqueue(c); err != nil {
			t.Fatal(err)
		}
	}
	step(t, loop, 2*len(log))
	if mustHash(t, loop) != mustHash(t, liveLoop) {
		t.Error("the replay went differently")
	}
}

func TestEnqueueRefuses(t *testing.T) {
	t.Parallel()
	queue, loop := newQueue(t)
	step(t, loop, 3)
	payload := []byte("1+1")
	if err := queue.Enqueue(Command{4, 10, 1, testID(1), payload}); err != nil {
		t.Fatal(err)
	}
	payload[0] = '2' // The queue must have its own copy.
	for _, tt := range []struct {
		name    string
		command Command
		want    error
	}{
		{"seat 0", Command{5, 11, 0, testID(2), nil}, ErrSeat},
		{"seat 17", Command{5, 11, 17, testID(2), nil}, ErrSeat},
		{"tick that ran", Command{3, 11, 1, testID(2), nil}, ErrTooLate},
		{"old sequence", Command{5, 10, 1, testID(2), nil}, ErrCommand},
		{"repeated ID", Command{5, 11, 1, testID(1), nil}, ErrCommand},
		{"large payload", Command{5, 11, 1, testID(2), make([]byte, MaxPayload+1)}, ErrCommand},
	} {
		if err := queue.Enqueue(tt.command); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", tt.name, err, tt.want)
		}
	}
	for _, seat := range []Seat{0, MaxSeats + 1} {
		if _, err := queue.Submit(seat, testID(2), nil); !errors.Is(err, ErrSeat) {
			t.Errorf("Submit from seat %d: %v", seat, err)
		}
	}
	step(t, loop, 2)
	if got := loop.World().log; !slices.Equal(got, []string{"4:1+1"}) {
		t.Errorf("ran %v, want only the valid command", got)
	}

	queue.last = 1<<63 - 1
	if _, err := queue.Submit(1, testID(3), nil); !errors.Is(err, ErrCommand) {
		t.Errorf("sequence overflow: %v", err)
	}
}

func TestBrokenRulesStopTheLoop(t *testing.T) {
	t.Parallel()
	for payload, want := range map[string]error{"1+666": ErrRules, "1+999": errRegister} {
		queue, loop := newQueue(t)
		submit(t, queue, 1, 1, payload)
		step(t, loop, 1)
		if err := loop.Step(); !errors.Is(err, want) || !strings.Contains(err.Error(), "command 1") {
			t.Errorf("%s: error = %v, want %v", payload, err, want)
		}
	}
	for i := range 3 {
		rules := registerRules()
		switch i {
		case 0:
			rules.Decode = nil
		case 1:
			rules.Owns = nil
		case 2:
			rules.Apply = nil
		}
		if _, err := NewQueue(rules); !errors.Is(err, ErrRules) {
			t.Errorf("missing function %d: %v", i, err)
		}
	}
	// This cannot happen through Enqueue. It means that the queue belongs to another loop.
	queue, loop := newQueue(t)
	queue.waiting = []Command{{Tick: 0, Seat: 1}}
	if err := loop.Step(); !errors.Is(err, ErrTooLate) {
		t.Errorf("missed command: %v", err)
	}
}

// A live match and a replay get the same commands at different times.
func TestReplayGivesTheSameHashes(t *testing.T) {
	t.Parallel()
	live, liveLoop := newQueue(t)
	replay, replayLoop := newQueue(t)
	for i := range 20 {
		c := Command{Tick(i + 2), Sequence(i + 1), 1, testID(i), []byte("1+1")}
		if i%5 == 0 {
			c.Payload = []byte("2+1")
		}
		if err := replay.Enqueue(c); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		payload := "1+1"
		if i%5 == 0 {
			payload = "2+1"
		}
		submit(t, live, 1, i, payload)
		step(t, liveLoop, 1)
		step(t, replayLoop, 1)
		if mustHash(t, liveLoop) != mustHash(t, replayLoop) {
			t.Fatalf("the hashes differ at tick %d", liveLoop.Tick())
		}
	}
	a, errA := EncodeState(liveLoop)
	b, errB := EncodeState(replayLoop)
	if errA != nil || errB != nil || !bytes.Equal(a, b) {
		t.Error("the snapshots differ although the same commands wait")
	}
	submit(t, live, 1, 100, "1+1")
	if c, err := EncodeState(liveLoop); err != nil || bytes.Equal(a, c) {
		t.Error("a snapshot does not hold the commands that wait")
	}
}

func TestQueueIsRestored(t *testing.T) {
	t.Parallel()
	queue, loop := newQueue(t)
	submit(t, queue, 1, 1, "1+5")
	step(t, loop, 2)
	submit(t, queue, 1, 2, "1+7")
	good, err := EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	restore := func(data []byte) (*testQueue, *Loop[*register], error) {
		queue, _ := newQueue(t)
		loop, err := DecodeState(data, &register{}, queue.System())
		return queue, loop, err
	}
	restored, restoredLoop, err := restore(good)
	if err != nil {
		t.Fatal(err)
	}
	if got := submit(t, restored, 1, 1, "1+5"); got.Result != Accepted {
		t.Errorf("a repeat after the restart got %+v", got)
	}
	if got := submit(t, restored, 1, 3, "1+9"); got != (Receipt{Waiting, 4, 3}) {
		t.Errorf("a new command after the restart got %+v", got)
	}
	step(t, restoredLoop, 2)
	if got := restoredLoop.World().sums[1]; got != 5+7+9 {
		t.Errorf("sum = %d, want 21", got)
	}

	for name, damage := range map[string]func(*testQueue){
		"unknown result":      func(q *testQueue) { q.results[0][0].result = resultCount },
		"unfinished result":   func(q *testQueue) { q.results[0][0].result = Waiting },
		"too many results":    func(q *testQueue) { q.results[0] = slices.Repeat(q.results[0], MaxRemembered+1) },
		"seat 0":              func(q *testQueue) { q.waiting[0].Seat = 0 },
		"tick that ran":       func(q *testQueue) { q.waiting[0].Tick = 2 },
		"sequence of nobody":  func(q *testQueue) { q.last = 1 },
		"commands not sorted": func(q *testQueue) { q.waiting = slices.Repeat(q.waiting, 2) },
		"large payload":       func(q *testQueue) { q.waiting[0].Payload = make([]byte, MaxPayload+1) },
	} {
		queue, loop, err := restore(good)
		if err != nil {
			t.Fatal(err)
		}
		damage(queue)
		data, err := EncodeState(loop)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := restore(data); !errors.Is(err, ErrEncoding) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

// Damaged state must never panic, and state that is accepted must be written back unchanged.
func FuzzDecodeState(f *testing.F) {
	queue, loop := newQueue(f)
	submit(f, queue, 1, 1, "1+5")
	for range 2 {
		if err := loop.Step(); err != nil {
			f.Fatal(err)
		}
	}
	submit(f, queue, 2, 2, "2+7")
	good, err := EncodeState(loop)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Add(good[:len(good)/2])
	f.Fuzz(func(t *testing.T, data []byte) {
		queue, _ := newQueue(t)
		loop, err := DecodeState(data, &register{}, queue.System())
		if err != nil {
			return
		}
		if got, err := EncodeState(loop); err != nil || !bytes.Equal(got, data) {
			t.Errorf("the state changed when it was loaded and saved: %v", err)
		}
		for range 3 {
			_ = loop.Step() // It may fail, but not panic.
		}
	})
}

func TestReservedCommandsRunOnlyOnceCommitted(t *testing.T) {
	t.Parallel()
	queue, loop := newQueue(t)
	reserve := func(seat Seat, id int, payload string) (Receipt, bool) {
		t.Helper()
		receipt, fresh, err := queue.Reserve(seat, testID(id), []byte(payload))
		if err != nil {
			t.Fatal(err)
		}
		return receipt, fresh
	}
	for i := 1; i <= 3; i++ {
		if got, fresh := reserve(1, i, fmt.Sprintf("1+%d", i)); !fresh || got != (Receipt{Waiting, 2, Sequence(i)}) {
			t.Errorf("reserved %+v, fresh %v", got, fresh)
		}
	}
	if got, fresh := reserve(1, 2, "1+900"); fresh || got != (Receipt{Waiting, 2, 2}) {
		t.Errorf("a repeat got %+v, fresh %v", got, fresh)
	}
	if err := queue.Commit(2); !errors.Is(err, ErrCommand) {
		t.Errorf("committing out of order: %v", err)
	}
	if err := queue.Commit(1); err != nil || queue.Last() != 1 {
		t.Errorf("Commit(1) = %v, last %d", err, queue.Last())
	}
	step(t, loop, 5)
	if want := []string{"2:1+1"}; !slices.Equal(loop.World().log, want) {
		t.Fatalf("ran %v, want %v", loop.World().log, want)
	}
	// The others are late now, and stay reserved until they have a new place.
	if err := queue.Commit(2); !errors.Is(err, ErrTooLate) {
		t.Errorf("committing a late command: %v", err)
	}
	reserve(2, 4, "2+4")
	placed := queue.Place(4)
	if len(placed) != 3 {
		t.Fatalf("placed %v", placed)
	}
	for i, c := range placed {
		if c.Tick != 9 || c.Sequence != Sequence(i+2) {
			t.Errorf("command %d is at tick %d", c.Sequence, c.Tick)
		}
	}
	queue.Release(2)
	for _, sequence := range []Sequence{3, 4} {
		if err := queue.Commit(sequence); err != nil {
			t.Fatal(err)
		}
	}
	if got, fresh := reserve(1, 2, "1+2"); !fresh || got.Sequence != 5 {
		t.Errorf("a released ID got %+v, fresh %v", got, fresh)
	}
	queue.Release(5)
	if got, _ := reserve(1, 6, "1+6"); got.Sequence != 6 {
		t.Errorf("sequence %d was given out twice", got.Sequence)
	}
	step(t, loop, 5)
	if want := []string{"2:1+1", "9:1+3", "9:2+4"}; !slices.Equal(loop.World().log, want) {
		t.Errorf("ran %v, want %v", loop.World().log, want)
	}
}

func TestReservedCommandsCountAsWaiting(t *testing.T) {
	t.Parallel()
	queue, _ := newQueue(t)
	for i := range MaxWaiting { // First some that wait for their tick, then some that wait to be stored.
		if i < 10 {
			submit(t, queue, 1, i, "1+1")
		} else if _, fresh, err := queue.Reserve(1, testID(i), []byte("1+1")); err != nil || !fresh {
			t.Fatal(fresh, err)
		}
	}
	if got, fresh, err := queue.Reserve(1, testID(999), nil); err != nil || fresh || got.Result != RateLimited {
		t.Errorf("a command too many got %+v, %v, %v", got, fresh, err)
	}
}

// Whether a command waits for the database depends on the clock, so no state may show it.
func TestReservedCommandsAreNotState(t *testing.T) {
	t.Parallel()
	queue, loop := newQueue(t)
	step(t, loop, 1)
	before, err := EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := queue.Reserve(1, testID(1), []byte("1+1")); err != nil {
		t.Fatal(err)
	}
	if after, err := EncodeState(loop); err != nil || !bytes.Equal(before, after) {
		t.Errorf("a reserved command changed the state, %v", err)
	}
}
