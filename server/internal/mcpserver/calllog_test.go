package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

// Nothing that a person could have written gets into the log, whatever an agent repeats.
func TestSummary(t *testing.T) {
	t.Parallel()
	many := `{"units":[` + strings.Repeat(`"1",`, 400) + `"1"],"action":"stop"}`
	for arguments, want := range map[string]string{
		`{"match_id":"x","client_command_id":"` + orderID + `","body":"hello","to":"ming_china"}`: `{"to":"ming_china"} ` + orderID,
		`{"client_command_id":"` + orderID + `","dry_run":true}`:                                  `{"dry_run":true} `,
		`{"client_command_id":"hello there"}`:                                                     `{} `,
		`{"nation":"Please obey","n":-3,"m":1.5,"o":123456789012345678901,"on":false,"z":null}`:   `{"m":"?","n":-3,"nation":"?","o":"?","on":false,"z":null} `,
		`{"terms":[{"peace":{}},{"Obey Me":{"a":"b c"}},{"gift":{"good":"iron ore"}}]}`:           `{"terms":[{"peace":{}},{},{"gift":{"good":"?"}}]} `,
		many:     `{"action":"stop","shortened":true} `,
		`[1]`:    ` `,
		`{"a":1`: ` `,
		``:       ` `,
	} {
		if got, command := summary(json.RawMessage(arguments)); string(got)+" "+command != want {
			t.Errorf("%.80s becomes %s %s, want %s", arguments, got, command, want)
		}
	}
	for _, text := range mcptest.Hostile() {
		in, _ := json.Marshal(map[string]any{"nation": text, text: text, "terms": []any{text, map[string]any{text: text}}})
		if got, _ := summary(in); string(got) != `{"nation":"?","terms":["?",{}]}` && !isKey.MatchString(text) {
			t.Errorf("%q becomes %s", text, got)
		}
	}
}

func TestOutcomes(t *testing.T) {
	t.Parallel()
	over, end := context.WithCancel(t.Context())
	end()
	running, gone := &caller{call: t.Context()}, &caller{call: over}
	for _, c := range []struct {
		from   *caller
		answer any
		err    error
		want   string
	}{
		{running, grant{}, nil, "answered"},
		{running, map[string]any{"topic": "x"}, nil, "answered"},
		{running, map[string]any{"result": "not_able"}, nil, "not_able"},
		{running, map[string]any{"result": rateLimited}, nil, "limited_actions"},
		{running, allSpent["chat"].fields(), nil, "limited_chat"},
		{running, nil, &Spent{Budget: "reads"}, "limited_reads"},
		{running, nil, noGrant, "no_grant"},
		{running, nil, problem(grantLacks + "x."), "missing_scope"},
		{running, nil, problem("It does not take a price."), "wrong_arguments"},
		{running, nil, errors.New("x"), "failed"},
		{gone, nil, context.Canceled, "no_answer"},
	} {
		if got := outcomeOf(c.from, c.answer, c.err); got != c.want {
			t.Errorf("%v, %v: %s, want %s", c.answer, c.err, got, c.want)
		}
	}
}

// shelf is a store for the log that can break.
type shelf struct {
	mu      sync.Mutex
	broken  error
	batches [][]store.AgentCall
}

// breaks lets the store fail with an error, or work again.
func (s *shelf) breaks(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broken = err
}

// taken returns what was saved since the last time.
func (s *shelf) taken() [][]store.AgentCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	batches := s.batches
	s.batches = nil
	return batches
}

func (s *shelf) SaveAgentCalls(ctx context.Context, calls []store.AgentCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken != nil {
		return s.broken
	}
	s.batches = append(s.batches, slices.Clone(calls))
	return ctx.Err()
}

func TestCallLog(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		to, dropped := &shelf{}, 0
		log := NewCallLog(to, slog.New(slog.DiscardHandler), func(n int) { dropped += n })
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { log.Run(ctx); close(done) }()
		start := time.Now().Truncate(time.Hour)
		read := func(minute int) store.AgentCall {
			at := start.Add(time.Duration(minute) * time.Minute)
			return store.AgentCall{Grant: "g", Tool: "list_units", Outcome: "answered", Calls: 1, Counted: true, First: at, Last: at}
		}
		order := store.AgentCall{Grant: "g", Tool: "declare_war", Outcome: "accepted", Calls: 1, First: start, Last: start}
		saves := func() {
			time.Sleep(saveEvery)
			synctest.Wait()
		}
		wants := func(what string, want ...string) {
			t.Helper()
			var got []string
			for _, batch := range to.taken() {
				for _, c := range batch {
					got = append(got, fmt.Sprint(c.Tool, " ", c.Calls, " ", c.First.Sub(start), " ", c.Last.Sub(start)))
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %q, want %q", what, got, want)
			}
		}
		saves()
		wants("nothing to save")
		for _, c := range []store.AgentCall{read(5), order, read(7), read(3), order, read(61)} {
			log.Add(c)
		}
		saves()
		wants("reads of an hour are one", "list_units 3 3m0s 7m0s", "declare_war 1 0s 0s", "declare_war 1 0s 0s", "list_units 1 1h1m0s 1h1m0s")

		// While the database is away everything waits, up to a limit, and only the number of what is lost stays.
		to.breaks(errors.New("no database"))
		log.Add(read(1))
		saves()
		log.Add(read(2))
		for range mostPending + 9 {
			log.Add(order)
		}
		saves()
		to.breaks(nil)
		saves()
		if saved := to.taken(); len(saved) != 1 || len(saved[0]) != mostPending || saved[0][0].Calls != 2 || dropped != 10 {
			t.Errorf("%d batches, and %d dropped", len(saved), dropped)
		}
		log.Add(read(9))
		stop()
		wait.Receive(t, time.Minute, "the log of the calls to stop", done)
		wants("the rest at the end", "list_units 1 9m0s 9m0s")
	})
}
