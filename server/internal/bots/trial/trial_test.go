package trial_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/bots"
	"github.com/dobizz/imperyalismo/server/internal/bots/driver"
	"github.com/dobizz/imperyalismo/server/internal/bots/planner"
	"github.com/dobizz/imperyalismo/server/internal/bots/trial"
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

const (
	hour = int(kernel.Governance)
	day  = 24 * hour
)

func load(t *testing.T) *content.Set {
	t.Helper()
	set, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func seed(n int) []byte { return fmt.Appendf(nil, "bot trial, seed number %04d......", n) }

func start(t *testing.T, config trial.Config) *trial.Trial {
	t.Helper()
	m, err := trial.New(config)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func run(t *testing.T, m *trial.Trial, ticks int) {
	t.Helper()
	for range ticks {
		if err := cmp.Or(m.Step(), audit(m)); err != nil {
			t.Fatal(err)
		}
	}
}

// audit does what the server does after every tick of the economy. It must never find anything in an honest match, because the
// server would pause it.
func audit(m *trial.Trial) error {
	if m.Tick()%kernel.Tick(kernel.Economy) != 0 {
		return nil
	}
	if found := m.Audit(); len(found) != 0 {
		return fmt.Errorf("the ledger does not add up at tick %d: %+v", m.Tick(), found)
	}
	return nil
}

// standing is how the nation of a seat does.
type standing struct {
	nation                string
	provinces, buildings  int
	people, money, income int64 // Whole units.
	food                  int64 // Minutes that the stock lasts.
	load, capacity        int64
	technologies          int
	// hungry, insolvent and overextended count the minutes in which the nation was so.
	hungry, indebted, insolvent, overextended int
	bankrupt                                  bool
	orders                                    trial.Orders
}

// look adds what a minute brought to the standing of a seat.
func (s *standing) look(m *trial.Trial, seat kernel.Seat) {
	state := m.State()
	id, _ := state.Nation(seat)
	hungry := false
	s.provinces, s.buildings, s.people = 0, 0, 0
	for p := range state.World.Provinces() {
		if p.Owner != id {
			continue
		}
		s.provinces++
		s.buildings += len(state.Economy.Buildings(p.ID))
		s.people += int64(state.Economy.Population(p.ID))
		hungry = hungry || state.Economy.People(p.ID).Unfed > 0
	}
	food := int64(0)
	for _, good := range []economy.Asset{"grain", "fish", "livestock"} {
		food += int64(state.Ledger.Balance(economy.NationAccount(id), good))
	}
	s.food = food / max(s.people, 1)
	s.people /= 1000
	f, g := state.Economy.Finances(state.Ledger, id), state.Economy.Governance(state.World, id)
	s.money, s.income = int64(f.Treasury)/1000, int64(f.Income)/1000
	s.load, s.capacity = g.Load, g.Capacity
	s.bankrupt = f.Stage == economy.Bankrupt
	count := func(n *int, yes bool) {
		if yes {
			*n++
		}
	}
	count(&s.hungry, hungry)
	count(&s.indebted, f.Treasury < 0)
	count(&s.insolvent, f.Stage >= economy.Insolvent)
	count(&s.overextended, g.Overextension >= 10)
	s.orders = m.Orders(seat)
	if view := m.Seen(seat); view != nil {
		s.technologies = len(view.GetTechnology().GetKnown())
	}
}

func (s *standing) failed() error {
	switch {
	case s.bankrupt || s.insolvent > 0:
		return errors.New("insolvent")
	case s.hungry > 0:
		return errors.New("famine")
	}
	return nil
}

const heading = "| Nation | Money | Income/h | People | Food (min) | Load | Provinces | Buildings | Technologies | Hungry (min) | " +
	"In debt (min) | Insolvent (min) | 10% overextended (min) | Commands (refused, most) |\n" +
	"| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |"

func (s *standing) String() string {
	return fmt.Sprintf("| %s | %d | %d | %d | %d | %d/%d | %d | %d | %d | %d | %d | %d | %d | %d (%d, %d) |",
		s.nation, s.money, s.income, s.people, s.food, s.load, s.capacity, s.provinces, s.buildings, s.technologies,
		s.hungry, s.indebted, s.insolvent, s.overextended, s.orders.Given, s.orders.Refused, s.orders.Most)
}

func nations(set *content.Set) (list []string) {
	for key, n := range set.Playable() {
		if len(n.Provinces) > 0 {
			list = append(list, key)
		}
	}
	return list
}

var levels = []string{"easy", "medium", "hard", "insane"}

// alone plays one nation with nobody else, and returns how it stood after an hour and at the end. It stops at
// once if the nation starves or cannot pay.
func alone(ctx context.Context, set *content.Set, number int, nation, level string, brain bots.New, days int64, ticks int) (early, late standing, err error) {
	m, err := trial.New(trial.Config{
		Content: set, Seed: seed(number), Days: days, Seats: []trial.Seat{{Nation: nation, Brain: brain, Level: level}},
	})
	if err != nil {
		return early, late, err
	}
	late.nation = nation
	for i := 1; i <= ticks; i++ {
		if err := cmp.Or(m.Step(), audit(m)); err != nil {
			return early, late, err
		}
		if i%int(kernel.Economy) == 0 {
			late.look(m, 1)
			if err := cmp.Or(late.failed(), ctx.Err()); err != nil {
				return early, late, fmt.Errorf("%w after %d minutes", err, i/int(kernel.Economy))
			}
		}
		if i == hour {
			early = late
		}
	}
	return early, late, nil
}

// These are nations with little food at the start, without any timber, far apart over the sea, with the most
// provinces, and with the fewest.
func TestAloneForHalfADay(t *testing.T) {
	set := load(t)
	for i, nation := range []string{"muscovy", "venice", "denmark", "ming_china", "kongo"} {
		t.Run(nation, func(t *testing.T) {
			t.Parallel()
			early, late, err := alone(t.Context(), set, 100+i, nation, levels[i%len(levels)], planner.New, 7, day/2)
			t.Logf("\n%s\n%s\n%s", heading, &early, &late)
			if err != nil {
				t.Fatal(err)
			}
			if late.people*100 < early.people*115 || late.buildings <= early.buildings || late.income <= early.income || late.money < 100 {
				t.Error("the economy stood still")
			}
			if late.overextended > 0 {
				t.Error("the nation outgrew its administration")
			}
			if late.orders.Given > 60 || late.orders.Refused > 0 {
				t.Errorf("the brain gave %+v", late.orders)
			}
		})
	}
}

// A server that restarts takes the memory of a brain.
func TestALostMemoryDoesNoHarm(t *testing.T) {
	t.Parallel()
	forgetful := func(g bots.Game) bots.Brain {
		return think(func(ctx context.Context, turn bots.Turn) []*pb.Command { return planner.New(g).Decide(ctx, turn) })
	}
	early, late, err := alone(t.Context(), load(t), 1, "ethiopia", "easy", forgetful, 7, 4*hour)
	if err != nil {
		t.Fatal(err)
	}
	if late.people <= early.people || late.buildings <= early.buildings || late.orders.Refused > 0 || late.orders.Given > 60 {
		t.Errorf("it went from\n%s\nto\n%s", &early, &late)
	}
}

type think func(context.Context, bots.Turn) []*pb.Command

func (f think) Decide(ctx context.Context, turn bots.Turn) []*pb.Command { return f(ctx, turn) }

func TestTheSameSeedGivesTheSameMatch(t *testing.T) {
	t.Parallel()
	set := load(t)
	play := func(number int) (kernel.Hash, trial.Orders) {
		m := start(t, trial.Config{Content: set, Seed: seed(number), Days: 7, Seats: []trial.Seat{
			{Nation: "portugal", Brain: planner.New, Level: "medium"},
			{Nation: "japan", Brain: planner.New, Level: "insane"},
			{Nation: "austria"},
		}})
		run(t, m, hour)
		hash, err := m.Hash()
		if err != nil {
			t.Fatal(err)
		}
		if m.Orders(3) != (trial.Orders{}) || m.Seen(3) != nil {
			t.Error("a seat without a brain gave orders")
		}
		return hash, m.Orders(1)
	}
	first, orders := play(1)
	if again, _ := play(1); again != first {
		t.Error("the same seed gave two matches")
	}
	if other, _ := play(2); other == first {
		t.Error("two seeds gave the same match")
	}
	if orders.Given == 0 {
		t.Error("nobody gave an order")
	}
}

// A bot gives no more orders once its nation has lost.
func TestLosersOfATrialStop(t *testing.T) {
	t.Parallel()
	turns := map[string]int{}
	resigns := func(g bots.Game) bots.Brain {
		return think(func(context.Context, bots.Turn) []*pb.Command {
			turns[g.Nation]++
			return []*pb.Command{{Intention: &pb.Command_Resign{Resign: &pb.Resign{}}}}
		})
	}
	m := start(t, trial.Config{Content: load(t), Seed: seed(1), Days: 7, Seats: []trial.Seat{
		{Nation: "portugal", Brain: resigns, Level: "insane"}, {Nation: "japan"}, {Nation: "austria"},
	}})
	run(t, m, 200)
	if _, lost := m.Fall(1); !lost || turns["portugal"] != 1 {
		t.Errorf("lost: %t, turns %v", lost, turns)
	}
}

func TestResultsReachTheBrain(t *testing.T) {
	var codes []pb.CommandResultCode
	turns := 0
	brain := func(bots.Game) bots.Brain {
		return think(func(_ context.Context, turn bots.Turn) []*pb.Command {
			for _, r := range turn.Results {
				codes = append(codes, r.Result.GetCode())
			}
			if turns++; turns > 1 {
				return nil
			}
			survey := func(province string) *pb.Command {
				return &pb.Command{Intention: &pb.Command_ProspectProvince{ProspectProvince: &pb.ProspectProvince{Province: province}}}
			}
			return []*pb.Command{survey(turn.View.GetEconomy().GetProvinces()[0].GetProvince()), survey("atlantis"), {}, nil}
		})
	}
	m := start(t, trial.Config{Content: load(t), Seed: seed(1), Seats: []trial.Seat{{Nation: "kongo", Brain: brain, Level: "insane"}}})
	run(t, m, 30)
	want := []pb.CommandResultCode{
		pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED, pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET,
		pb.CommandResultCode_COMMAND_RESULT_CODE_MALFORMED,
	}
	if !slices.Equal(codes, want) {
		t.Errorf("the brain learned %v", codes)
	}
	if got := m.Orders(1); got != (trial.Orders{Given: 4, Refused: 3, Most: 4}) {
		t.Errorf("Orders() = %+v", got)
	}
}

// A match that breaks its own rules ends the trial, as it does on a server.
func TestABrokenMatchEndsTheTrial(t *testing.T) {
	set := load(t)
	brain := func(bots.Game) bots.Brain {
		return think(func(_ context.Context, turn bots.Turn) []*pb.Command {
			province := turn.View.GetEconomy().GetProvinces()[0].GetProvince()
			return []*pb.Command{{Intention: &pb.Command_ProspectProvince{ProspectProvince: &pb.ProspectProvince{Province: province}}}}
		})
	}
	m := start(t, trial.Config{Content: set, Seed: seed(1), Seats: []trial.Seat{{Nation: "kongo", Brain: brain, Level: "easy"}}})
	run(t, m, 5*int(kernel.Economy))
	m.State().Ledger = economy.NewLedger(set) // Without the money that is set aside for the survey.
	var err error
	for range hour {
		if err = m.Step(); err != nil {
			break
		}
	}
	if err == nil {
		t.Error("the trial went on")
	}
}

func TestTooManyCommandsAtATime(t *testing.T) {
	brain := func(bots.Game) bots.Brain {
		return think(func(context.Context, bots.Turn) []*pb.Command {
			list := make([]*pb.Command, 50)
			for i := range list {
				list[i] = &pb.Command{Intention: &pb.Command_CancelResearch{CancelResearch: &pb.CancelResearch{Technology: strconv.Itoa(i)}}}
			}
			return list
		})
	}
	// Two seats decide in different ticks, and none of them can have more than 64 commands waiting.
	m := start(t, trial.Config{Content: load(t), Seed: seed(1), Seats: []trial.Seat{{Nation: "kongo", Brain: brain, Level: "insane"}}})
	run(t, m, 20)
	if got := m.Orders(1); got.Given < 100 || got.Refused < 100 || got.Most != 50 {
		t.Errorf("Orders() = %+v", got)
	}
}

func TestWhatATrialRefuses(t *testing.T) {
	set := load(t)
	for name, c := range map[string]struct {
		config trial.Config
		want   error
	}{
		"too many seats": {trial.Config{Content: set, Seed: seed(1), Seats: make([]trial.Seat, 17)}, trial.ErrSeats},
		"no seats":       {trial.Config{Content: set, Seed: seed(1)}, nil},
		"a short seed":   {trial.Config{Content: set, Seed: []byte("short"), Seats: []trial.Seat{{Nation: "kongo"}}}, nil},
	} {
		if m, err := trial.New(c.config); err == nil || m != nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	m := start(t, trial.Config{Content: set, Seed: seed(1), Seats: []trial.Seat{{Nation: "kongo", Level: "insane", Brain: func(bots.Game) bots.Brain {
		return think(func(context.Context, bots.Turn) []*pb.Command { panic("lost") })
	}}}})
	var err error
	for range 20 {
		err = cmp.Or(err, m.Step())
	}
	if !errors.Is(err, driver.ErrPanic) || !strings.Contains(err.Error(), "kongo") {
		t.Errorf("a crash gave %v", err)
	}
}

// trialDays returns for how many days the long checks run, which `make bot-trial` sets.
func trialDays(t *testing.T) int64 {
	t.Helper()
	text := os.Getenv("BOT_TRIAL_DAYS")
	if text == "" {
		t.Skip("set BOT_TRIAL_DAYS, or run make bot-trial")
	}
	days, err := strconv.ParseInt(text, 10, 64)
	if err != nil || days < 1 {
		t.Fatalf("BOT_TRIAL_DAYS=%s", text)
	}
	return days
}

// progress goes to the output at once, unlike what t.Log says.
func progress(format string, args ...any) {
	_, _ = fmt.Fprintf(os.Stderr, "%s "+format+"\n", append([]any{time.Now().Format(time.TimeOnly)}, args...)...)
}

// BOT_TRIAL_NATIONS names those to play, or all if it is empty. BOT_TRIAL_LEVEL is the level of all, which take turns otherwise.
func TestAloneForAWholeMatch(t *testing.T) {
	days, set := max(2, trialDays(t)), load(t)
	list := nations(set)
	if some := os.Getenv("BOT_TRIAL_NATIONS"); some != "" {
		list = strings.Split(some, ",")
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	results := make([]standing, len(list))
	places := make(chan struct{}, min(4, runtime.GOMAXPROCS(0)))
	var failures atomic.Int32
	done := make(chan struct{})
	for i, nation := range list {
		go func() {
			defer func() { done <- struct{}{} }()
			places <- struct{}{}
			defer func() { <-places }()
			if ctx.Err() != nil {
				return
			}
			began := time.Now()
			number := slices.Index(nations(set), nation) + 1
			level := cmp.Or(os.Getenv("BOT_TRIAL_LEVEL"), levels[number%len(levels)])
			early, late, err := alone(ctx, set, number, nation, level, planner.New, 7, int(days)*day)
			results[i] = late
			if err == nil && 2*late.people < 3*early.people { // It takes less than two days to grow so much.
				err = errors.New("no growth")
			}
			progress("seed %d, %s, %s: %v in %s\n%s", number, nation, level, cmp.Or(err, errors.New("passed")), time.Since(began).Round(time.Second), &late)
			if err != nil && !errors.Is(err, context.Canceled) {
				failures.Add(1)
				t.Errorf("seed %d, %s, %s: %v", number, nation, level, err)
				stop()
			}
		}()
	}
	for range list {
		<-done // Ends without a limit: these matches take as long as they take, and the run has a limit of its own.
	}
	var table strings.Builder
	for i := range results {
		table.WriteString("\n" + results[i].String())
	}
	progress("%d of %d failed\n%s%s", failures.Load(), len(list), heading, table.String())
}

// This is only for information: nothing here has to hold.
func TestAllSeatsForADay(t *testing.T) {
	trialDays(t)
	set := load(t)
	config := trial.Config{Content: set, Seed: seed(1), Days: 7}
	var r record
	for i, nation := range nations(set)[:kernel.MaxSeats] {
		config.Seats = append(config.Seats, trial.Seat{Nation: nation, Brain: r.listen(planner.New), Level: levels[i%len(levels)]})
	}
	m := start(t, config)
	began := time.Now()
	list := make([]standing, len(config.Seats))
	for i := 1; i <= day; i++ {
		if err := cmp.Or(m.Step(), audit(m)); err != nil {
			t.Fatal(err)
		}
		if i%int(kernel.Economy) == 0 {
			for at := range list {
				list[at].nation = config.Seats[at].Nation
				list[at].look(m, kernel.Seat(at+1)) //nolint:gosec // At most 16.
			}
		}
	}
	var table strings.Builder
	for i := range list {
		table.WriteString("\n" + list[i].String())
	}
	progress("16 bots for a day in %s\n%s%s\n%v\njoined: %v", time.Since(began).Round(time.Second), heading, table.String(), &r, arena{m, t}.joined())
	if r.did["ChooseEvent"] == 0 { // The Reformation asks Austria within that day.
		t.Error("no bot has answered a historical event")
	}
}
