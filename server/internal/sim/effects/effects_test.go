package effects

import (
	"math"
	"os"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

func load(t *testing.T) *content.Set {
	t.Helper()
	set, err := content.Load(os.DirFS("../../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestNoEffects(t *testing.T) {
	var nobody *Effects
	for name, e := range map[string]*Effects{"nil": nobody, "nothing known": New(load(t), nil)} {
		if e.Number("tax_per_population", 7) != 7 || e.Output("grain", 8) != 8 || e.Unit("cavalry", content.StatCost, 9) != 9 {
			t.Errorf("%s: a number changed", name)
		}
		if !e.Allows(nil) || e.Allows([]content.TechRef{"gunpowder"}) {
			t.Errorf("%s: Allows() is wrong", name)
		}
	}
}

// Every effect in the content reaches its number, alone and added to all others.
func TestEveryEffect(t *testing.T) {
	set := load(t)
	value := func(e *Effects, x content.TechEffect) int64 {
		switch x.Kind {
		case content.TechEffectBalance:
			return e.Number(string(x.Number), 100_000)
		case content.TechEffectOutput:
			return e.Output(string(x.Good), 100_000)
		case content.TechEffectUnit:
			return e.Unit(x.Class, x.Stat, 100_000)
		}
		return 0
	}
	var all []content.TechRef
	sums := map[content.TechEffect]int64{} // By effect without its percentage.
	kinds := map[string]int{}
	for key, tech := range set.Techs.All() {
		all = append(all, content.TechRef(key))
		alone := New(set, []content.TechRef{content.TechRef(key)})
		if !alone.Allows([]content.TechRef{content.TechRef(key)}) {
			t.Errorf("%s is not known", key)
		}
		for _, x := range tech.Effects {
			kinds[x.Kind]++
			if x.Percent == 0 { // It unlocks something.
				continue
			}
			if got, want := value(alone, x), 100_000+1000*x.Percent; got != want {
				t.Errorf("%s: %+v gives %d, want %d", key, x, got, want)
			}
			percent := x.Percent
			x.Percent = 0
			sums[x] += percent
		}
	}
	everything := New(set, all)
	for x, sum := range sums {
		if got, want := value(everything, x), max(0, 100_000+1000*sum); got != want {
			t.Errorf("all together: %+v gives %d, want %d", x, got, want)
		}
	}
	if kinds[content.TechEffectBalance] == 0 || kinds[content.TechEffectOutput] == 0 || kinds[content.TechEffectUnit] == 0 {
		t.Errorf("effects = %v, want every kind", kinds)
	}
}

func TestAllowsNeedsEverything(t *testing.T) {
	e := New(load(t), []content.TechRef{"gunpowder"})
	if !e.Allows([]content.TechRef{"gunpowder"}) || e.Allows([]content.TechRef{"gunpowder", "weaving"}) {
		t.Error("one of two technologies is not enough")
	}
}

func TestPercent(t *testing.T) {
	for _, tt := range []struct{ value, percent, want int64 }{
		{0, 130, 0},
		{1, 99, 0},
		{199, 50, 99},
		{15, 80, 12},
		{1000, 0, 0},
		{math.MaxInt64, 100, math.MaxInt64},
		{math.MaxInt64 / 2, 200, math.MaxInt64 - 1},
	} {
		if got := Percent(tt.value, tt.percent); got != tt.want {
			t.Errorf("Percent(%d, %d) = %d, want %d", tt.value, tt.percent, got, tt.want)
		}
	}
	// Technologies cannot make a number negative.
	e := &Effects{changes: map[target]int64{{kind: content.TechEffectOutput, what: "grain"}: -150}}
	if got := e.Output("grain", 10); got != 0 {
		t.Errorf("150%% less gives %d", got)
	}
}
