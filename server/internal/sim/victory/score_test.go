package victory

import (
	"errors"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
	"github.com/dobizz/imperyalismo/server/internal/sim/world/worldtest"
)

// scoreContent returns the content of the game with other balance numbers for scores.
func scoreContent(t *testing.T, changes map[string]string) *content.Set {
	t.Helper()
	files, root := fstest.MapFS{}, os.DirFS("../../../../content")
	if err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, name)
		files[name] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	file := files["balance/score.yaml"]
	for key, value := range changes {
		file.Data = regexp.MustCompile(`(key: `+key+` .*\n\s*value: )\d+`).ReplaceAll(file.Data, []byte("${1}"+value))
	}
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func scoreRules(t *testing.T) *Rules {
	t.Helper()
	r, err := NewRules(scoreContent(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The check of task P7-09. The weights are those of the game: 40, 30, 15 and 15 for the economy, 30, 25, 25 and 20 for
// diplomacy, and 40, 40 and 20 for the military, so a leader in net worth gets 400 points for it. Net worth, income, strength
// and borders are compared for each province of the start, and all points for war take 300 war points.
func TestScoresByHand(t *testing.T) {
	t.Parallel()
	nations := []Measures{
		{
			Nation: 1, Start: 10, NetWorth: 1000, Income: 50, FoodSecurity: 24_000, LuxurySupply: 0,
			Reputation: 70, Treaties: 900, Vassals: 0, Strength: 6, War: 60, Borders: 1,
		},
		{
			Nation: 2, Start: 5, NetWorth: 250, Income: 100, FoodSecurity: 12_000, LuxurySupply: 30,
			Reputation: 100, Treaties: 300, Vassals: 1, Strength: 7, War: 0, Borders: 3,
		},
		{
			Nation: 3, Start: 5, NetWorth: -500, Income: 10, FoodSecurity: 0, LuxurySupply: 10,
			Reputation: 50, Treaties: 0, Vassals: 2, Strength: 0, War: 150, Borders: 3,
		},
	}
	// Nobody has won a vote in a Congress, so nobody gets the 200 points for that.
	want := []Score{
		{
			Nation:     2,
			Economy:    725, // 400*50/100 + 300*20/20 + 150*12/24 + 150*30/30 = 200 + 300 + 75 + 150
			Diplomacy:  508, // 300*100/100 + 250*300/900 + 250*1/2 = 300 + 83.33 + 125, rounded only once
			Military:   600, // 400*1.4/1.4 + 400*0/300 + 200*0.6/0.6 = 400 + 0 + 200
			Reputation: 100, // In all 1,833.
		},
		{
			Nation:     1,
			Economy:    625, // 400*100/100 + 300*5/20 + 150*24/24 + 150*0/30 = 400 + 75 + 150 + 0
			Diplomacy:  460, // 300*70/100 + 250*900/900 + 250*0/2 = 210 + 250 + 0
			Military:   284, // 400*0.6/1.4 + 400*60/300 + 200*0.1/0.6 = 171.43 + 80 + 33.33
			Reputation: 70,  // In all 1,369.
		},
		{
			Nation:     3,
			Economy:    80,  // A debt is 0. 300*2/20 + 150*10/30 = 30 + 50
			Diplomacy:  400, // 300*50/100 + 0 + 250*2/2 = 150 + 0 + 250
			Military:   400, // 0 + 400*150/300 + 200*0.6/0.6 = 0 + 200 + 200
			Reputation: 50,  // In all 880.
		},
	}
	rules := scoreRules(t)
	got := rules.Score(nations)
	if !slices.Equal(got, want) {
		t.Errorf("scores\n%+v, want\n%+v", got, want)
	}
	for i, total := range []int64{1833, 1369, 880} {
		if got[i].Total() != total {
			t.Errorf("place %d has %d points, want %d", i+1, got[i].Total(), total)
		}
	}
	slices.Reverse(nations)
	if again := rules.Score(nations); !slices.Equal(again, want) {
		t.Errorf("in another order: %+v", again)
	}
}

// What grows with the land is compared for each province of the start, and nothing else is.
func TestSizeIsComparedWithTheStart(t *testing.T) {
	t.Parallel()
	of := func(nation world.NationID, start, size, rest int64) Measures {
		return Measures{nation, start, size, size, rest, rest, rest, rest, rest, rest, size, rest, size}
	}
	rules := scoreRules(t)
	for _, tt := range []struct {
		what        string
		large, tiny Measures
		first       world.NationID
	}{
		{"both are as large as at the start", of(1, 19, 1900, 50), of(2, 4, 400, 50), 1},
		{"the small one has grown", of(1, 19, 1900, 50), of(2, 4, 500, 50), 2},
		{"the large one has more of the rest", of(1, 19, 1900, 51), of(2, 4, 400, 50), 1},
		{"one without land at the start", of(1, 1, 100, 50), of(2, 0, 101, 50), 2},
	} {
		got := rules.Score([]Measures{tt.large, tt.tiny})
		if got[0].Nation != tt.first {
			t.Errorf("%s: %+v", tt.what, got)
		}
		if tie := got[0].Total() == got[1].Total(); tie != (tt.what == "both are as large as at the start") {
			t.Errorf("%s: %d and %d points", tt.what, got[0].Total(), got[1].Total())
		}
	}
}

// Who alone has fought gets all points for war only for a real one.
func TestASkirmishIsNoConquest(t *testing.T) {
	t.Parallel()
	rules, err := NewRules(scoreContent(t, map[string]string{
		"score_military_strength": "50", "score_military_war": "30", "score_military_borders": "20", "score_military_war_full": "300",
	}))
	if err != nil {
		t.Fatal(err)
	}
	for war, want := range map[int64]int64{0: 0, 8: 8, 100: 100, 299: 299, 300: 300, 900: 300} {
		if got := rules.Score([]Measures{{Nation: 1, War: war}, {Nation: 2}}); got[0].Military != want {
			t.Errorf("%d war points of one nation: %+v, want %d", war, got, want)
		}
	}
	if got := rules.Score([]Measures{{Nation: 1, War: 300}, {Nation: 2, War: 600}}); got[0].Military != 300 || got[1].Military != 150 {
		t.Errorf("beyond the limit the largest value counts: %+v", got)
	}
}

func TestExtremeScores(t *testing.T) {
	t.Parallel()
	const most = math.MaxInt64
	all := func(nation world.NationID, v int64) Measures {
		return Measures{nation, 1, v, v, v, v, v, v, v, v, v, v, v}
	}
	for name, tt := range map[string]struct {
		nations []Measures
		want    []Score
	}{
		"nobody": {nil, []Score{}},
		"nothing at all": {
			[]Measures{all(1, 0), all(2, 0)}, []Score{{Nation: 1}, {Nation: 2}},
		},
		"all in debt": {
			[]Measures{all(1, -5), all(2, math.MinInt64)}, []Score{{Nation: 1, Reputation: -5}, {Nation: 2, Reputation: math.MinInt64}},
		},
		"alone":       {[]Measures{all(4, 300)}, []Score{{4, 1000, 1000, 1000, 300}}},
		"the same":    {[]Measures{all(2, most), all(1, most)}, []Score{{1, 1000, 1000, 1000, most}, {2, 1000, 1000, 1000, most}}},
		"almost":      {[]Measures{all(1, most-1), all(2, most)}, []Score{{2, 1000, 1000, 1000, most}, {1, 999, 999, 999, most - 1}}},
		"almost none": {[]Measures{all(1, 1), all(2, most)}, []Score{{2, 1000, 1000, 1000, most}, {1, 0, 0, 0, 1}}},
	} {
		if got := scoreRules(t).Score(tt.nations); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
	}
}

func TestTies(t *testing.T) {
	t.Parallel()
	// The total decides, then the lowest category, then the reputation, and then the place in the match.
	want := []Score{
		{9, 401, 300, 300, 10},
		{8, 340, 330, 330, 10}, // 1,000 in all, like the rest.
		{7, 300, 400, 300, 60}, // Its lowest is 300, like that of the next ones.
		{2, 300, 300, 400, 50},
		{3, 400, 300, 300, 50},
		{1, 500, 299, 201, 100},
		{4, 1000, 0, 0, 100},
	}
	for range 20 {
		got := slices.Clone(want)
		rand.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
		if slices.SortFunc(got, Score.compare); !slices.Equal(got, want) {
			t.Fatalf("order %+v", got)
		}
	}

	// The same from the measures. All have a reputation of 100, which is 300 points for diplomacy.
	got := scoreRules(t).Score([]Measures{
		{Nation: 1, NetWorth: 10, Income: 10, FoodSecurity: 10, LuxurySupply: 10, Reputation: 100},                                // 1000 + 300 + 0
		{Nation: 2, NetWorth: 5, Income: 5, FoodSecurity: 5, LuxurySupply: 5, Reputation: 100, Strength: 5, War: 150, Borders: 5}, // 500 + 300 + 500
		{Nation: 3, Reputation: 100, Strength: 10, War: 300, Borders: 10},                                                         // 0 + 300 + 1000
	})
	if len(got) != 3 || got[0] != (Score{2, 500, 300, 500, 100}) || got[1].Nation != 1 || got[2].Nation != 3 {
		t.Errorf("scores %+v", got)
	}
}

func TestNewRulesChecksTheBalance(t *testing.T) {
	t.Parallel()
	if _, err := NewRules(worldtest.Content()); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), "score_supply_hours") {
		t.Errorf("without the numbers: %v", err)
	}
	for want, changes := range map[string]map[string]string{
		"score_economy add up to 101":              {"score_economy_income": "31"},
		"score_diplomacy add up to 99":             {"score_diplomacy_congress": "19"},
		"score_military add up to 0":               {"score_military_strength": "0", "score_military_war": "0", "score_military_borders": "0"},
		"score_military_war must be from 0 to 100": {"score_military_war": "130"},
		"score_military_war_full must be from 1":   {"score_military_war_full": "0"},
		"score_delay_hours must be from 1":         {"score_delay_hours": "0"},
		"score_supply_hours must be from 1":        {"score_supply_hours": "0"},
		"score_season_days must be from 1":         {"score_season_days": "0"},
		"score_season_days must be longer than":    {"score_season_days": "1", "score_delay_hours": "24"},
		"score_band_strong must be from 401":       {"score_band_strong": "400"},
		"score_band_leading must be from 601":      {"score_band_leading": "1001"},
	} {
		if _, err := NewRules(scoreContent(t, changes)); !errors.Is(err, ErrBalance) || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", changes, err, want)
		}
	}
	r, err := NewRules(scoreContent(t, map[string]string{"score_military_war": "0", "score_military_strength": "80"}))
	if err != nil || r.SupplyHours() != 24 {
		t.Errorf("a measure without weight: %v", err)
	}
}

func TestBands(t *testing.T) {
	t.Parallel()
	r := scoreRules(t)
	for points, want := range map[int64]Band{
		0: Trailing, 199: Trailing, 200: Weak, 399: Weak, 400: Average, 599: Average, 600: Strong, 799: Strong, 800: Leading, 1000: Leading,
	} {
		if got := r.band(points); got != want {
			t.Errorf("%d points are in band %d, want %d", points, got, want)
		}
	}
}

// Players see a sample once it is six hours old, and until the next one is.
func TestBoardShowsOldSamples(t *testing.T) {
	t.Parallel()
	b := NewBoard(scoreRules(t))
	for n := range kernel.Tick(12) {
		now := (n + 1) * hour
		b.Record(now, []Score{{Nation: 2, Military: int64(n) * 100}, {Nation: 1, Economy: 900, Diplomacy: 250, Military: 400}})
		for _, tick := range []kernel.Tick{now, now + hour - 1} {
			s, ok := b.Shown(tick)
			if ok != (now >= 7*hour) {
				t.Fatalf("tick %d: something is there: %v", tick, ok)
			}
			if !ok {
				continue
			}
			old := now - 6*hour
			want := []Bands{{1, Leading, Weak, Average}, {2, Trailing, Trailing, b.rules.band(int64(old/hour-1) * 100)}}
			if s.Tick != old || !slices.Equal(s.Nations, want) {
				t.Errorf("tick %d shows %+v, want %+v of tick %d", tick, s, want, old)
			}
		}
	}
	if len(b.samples) != 7 { // The one that is shown and the six that wait.
		t.Errorf("it keeps %d samples", len(b.samples))
	}

	loop, err := kernel.NewLoop([]byte("sixteen byte seed"), b)
	if err != nil {
		t.Fatal(err)
	}
	data, err := kernel.EncodeState(loop)
	if err != nil {
		t.Fatal(err)
	}
	loaded := NewBoard(b.rules)
	if _, err := kernel.DecodeState(data, loaded); err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(b.samples, loaded.samples, func(x, y Sample) bool { return x.Tick == y.Tick && slices.Equal(x.Nations, y.Nations) }) {
		t.Errorf("loaded %+v, want %+v", loaded.samples, b.samples)
	}
	if err := loaded.Validate(worldtest.New()); err != nil {
		t.Error(err)
	}
}

func TestValidateBoard(t *testing.T) {
	t.Parallel()
	fine := Bands{1, Weak, Weak, Weak}
	for name, samples := range map[string][]Sample{
		"not a full hour":     {{hour + 1, nil}},
		"before the match":    {{0, nil}},
		"in the wrong order":  {{2 * hour, nil}, {hour, nil}},
		"an unknown nation":   {{hour, []Bands{{60, Weak, Weak, Weak}}}},
		"a nation twice":      {{hour, []Bands{fine, fine}}},
		"no band":             {{hour, []Bands{{1, Weak, noBand, Weak}}}},
		"a band that is none": {{hour, []Bands{{1, Weak, Weak, bandEnd}}}},
	} {
		b := NewBoard(nil)
		b.samples = samples
		if err := b.Validate(worldtest.New()); !errors.Is(err, ErrBoard) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b := NewBoard(nil)
	b.samples = []Sample{{hour, []Bands{fine, {2, Leading, Trailing, Weak}}}, {2 * hour, nil}}
	if err := b.Validate(worldtest.New()); err != nil {
		t.Error(err)
	}
}
