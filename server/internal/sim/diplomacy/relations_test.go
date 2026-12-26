package diplomacy

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

const hour = kernel.Tick(kernel.Governance)

func load(t *testing.T, files fs.FS) *content.Set {
	t.Helper()
	set, err := content.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// testRules has small numbers of its own, so that tests do not depend on the balance. Every cause that
// is not listed changes a relation by 1.
func testRules(t *testing.T, changes map[string]int64) *content.Set {
	t.Helper()
	numbers := map[string]int64{
		"relation_minimum": -100, "relation_maximum": 100, "relation_drift_hours": 1,
		"reputation_minimum": 0, "reputation_maximum": 100, "reputation_start": 70, "reputation_drift_hours": 4,
	}
	for _, cause := range causes {
		numbers["relation_"+string(cause)] = 1
	}
	for key, n := range map[string]int64{
		"relation_alliance": 40, "relation_gift": 10, "relation_treaty_broken": -60, "relation_embargo": -25,
		"reputation_treaty_kept": 2, "reputation_call_honoured": 25, "reputation_treaty_broken": -20,
	} {
		numbers[key] = n
	}
	for key, n := range changes {
		numbers[key] = n
	}
	var file strings.Builder
	for key, n := range numbers {
		if n != missing {
			fmt.Fprintf(&file, "- {key: %s, value: %d}\n", key, n)
		}
	}
	return load(t, fstest.MapFS{"balance/a.yaml": {Data: []byte(file.String())}})
}

const missing = 1 << 40

func newRelations(t *testing.T, set *content.Set, nations ...world.NationID) *Relations {
	t.Helper()
	r, err := NewRelations(set, nations)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func record(t *testing.T, r *Relations, cause Cause, actor, other world.NationID, times int) {
	t.Helper()
	for range times {
		if err := r.Record(cause, actor, other); err != nil {
			t.Fatal(err)
		}
	}
}

// wantValues checks a relation in both directions and that the causes add up to both values.
func wantValues(t *testing.T, r *Relations, a, b world.NationID, relation, reputation int64) {
	t.Helper()
	there, ok := r.Relation(a, b)
	back, okBack := r.Relation(b, a)
	if !ok || !okBack || there != relation || back != relation {
		t.Errorf("relation of %d and %d = %d and %d, want %d", a, b, there, back, relation)
	}
	trust, ok := r.Reputation(a)
	if !ok || trust != reputation {
		t.Errorf("reputation of %d = %d, want %d", a, trust, reputation)
	}
	sum := func(list []Points) (n int64) {
		for _, p := range list {
			n += p.Points
		}
		return n
	}
	if got := sum(r.RelationCauses(b, a)); got != relation {
		t.Errorf("causes of the relation add up to %d, want %d", got, relation)
	}
	if got := sum(r.ReputationCauses(a)) + r.reputation.start; got != reputation {
		t.Errorf("causes of the reputation add up to %d, want %d", got, reputation)
	}
}

// TestRepositoryCauses checks each cause with the real balance numbers.
func TestRepositoryCauses(t *testing.T) {
	set := load(t, os.DirFS("../../../../content"))
	tests := []struct {
		cause                Cause
		relation, reputation int64
	}{
		{TradeAgreement, 10, 0},
		{TradeCompleted, 1, 0},
		{EmbassyOpened, 5, 0},
		{NonAggressionPact, 10, 0},
		{DefensivePact, 20, 0},
		{Alliance, 40, 0},
		{RoyalMarriage, 25, 0},
		{Gift, 10, 0},
		{TreatyKept, 5, 2},
		{CallHonoured, 30, 5},
		{PeaceSigned, 20, 0},
		{CauseEmbargo, -25, 0},
		{LoanDefault, -30, -10},
		{SpyCaught, -30, 0},
		{CallRefused, -50, -15},
		{TreatyBroken, -60, -20},
		{WarDeclared, -80, 0},
		{WarWithoutCause, -100, -15},
		{MinorConquered, -50, -10},
		{Condemned, 0, -20},
	}
	tested := make([]Cause, 0, len(tests))
	for _, tt := range tests {
		tested = append(tested, tt.cause)
		t.Run(string(tt.cause), func(t *testing.T) {
			r := newRelations(t, set, 1, 2, 3)
			record(t, r, tt.cause, 2, 3, 1)
			wantValues(t, r, 2, 3, tt.relation, 70+tt.reputation)
			wantValues(t, r, 3, 2, tt.relation, 70)
			wantValues(t, r, 1, 2, 0, 70)
			wantValues(t, r, 1, 3, 0, 70)
			want := []Points{{tt.cause, tt.relation}}
			if tt.relation == 0 {
				want = nil
			}
			if got := r.RelationCauses(2, 3); !slices.Equal(got, want) {
				t.Errorf("causes = %v, want %v", got, want)
			}
		})
	}
	if !slices.Equal(tested, AllCauses()) {
		t.Errorf("tested %v\nwant %v", tested, AllCauses())
	}
}

// TestRepositoryNumbers finds balance numbers for causes that do not exist, and limits that differ from
// the design.
func TestRepositoryNumbers(t *testing.T) {
	set := load(t, os.DirFS("../../../../content"))
	r := newRelations(t, set)
	if s := r.relation; s.minimum != -200 || s.maximum != 200 || s.start != 0 || s.drift != hour {
		t.Errorf("relation = %+v", s)
	}
	if s := r.reputation; s.minimum != 0 || s.maximum != 100 || s.start != 70 || s.drift != 4*hour {
		t.Errorf("reputation = %+v", s)
	}
	for key := range set.Balance.All() {
		for _, prefix := range []string{"relation_", "reputation_"} {
			name, ok := strings.CutPrefix(key, prefix)
			rule := slices.Contains([]string{"minimum", "maximum", "start", "drift_hours"}, name)
			if ok && !rule && !slices.Contains(causes, Cause(name)) {
				t.Errorf("%s is for no cause", key)
			}
		}
	}
}

func TestLimits(t *testing.T) {
	r := newRelations(t, testRules(t, nil), 1, 2)
	record(t, r, Alliance, 1, 2, 2)
	wantValues(t, r, 1, 2, 80, 70)
	record(t, r, Alliance, 1, 2, 5)
	wantValues(t, r, 1, 2, 100, 70)
	record(t, r, Gift, 1, 2, 1)
	if got, want := r.RelationCauses(1, 2), []Points{{Alliance, 100}}; !slices.Equal(got, want) {
		t.Errorf("a cause at the limit left points: %v, want %v", got, want)
	}
	record(t, r, TreatyBroken, 1, 2, 3)
	wantValues(t, r, 1, 2, -80, 10)
	record(t, r, TreatyBroken, 1, 2, 3)
	wantValues(t, r, 1, 2, -100, 0)
	record(t, r, CallHonoured, 1, 2, 5)
	wantValues(t, r, 1, 2, -95, 100)
}

func TestDrift(t *testing.T) {
	r := newRelations(t, testRules(t, nil), 1, 2, 3)
	record(t, r, Gift, 1, 2, 1)
	record(t, r, TreatyBroken, 2, 3, 1)
	r.Drift(hour + 1) // Not a governance tick.
	wantValues(t, r, 1, 2, 10, 70)
	for h := range kernel.Tick(9) {
		r.Drift((h + 1) * hour)
	}
	wantValues(t, r, 1, 2, 1, 70)
	wantValues(t, r, 2, 3, -51, 52) // 9 steps of the relation and 2 of the reputation.
	r.Drift(10 * hour)
	wantValues(t, r, 1, 2, 0, 70)
	if got := r.RelationCauses(1, 2); len(got) != 0 {
		t.Errorf("a faded cause is still there: %v", got)
	}
	for h := range kernel.Tick(100) {
		r.Drift((h + 11) * hour)
	}
	wantValues(t, r, 2, 3, 0, 70)
	fresh := newRelations(t, testRules(t, nil), 1, 2, 3)
	if !bytes.Equal(encode(t, r), encode(t, fresh)) {
		t.Error("relations that faded away differ from new ones")
	}
}

// TestDriftKeepsLimits has more causes on one side than on the other, so that fading alone would carry
// the value past its limit.
func TestDriftKeepsLimits(t *testing.T) {
	set := testRules(t, map[string]int64{"relation_loan_default": -5, "relation_spy_caught": -5, "relation_embassy_opened": 5})
	r := newRelations(t, set, 1, 2)
	record(t, r, LoanDefault, 1, 2, 2)
	record(t, r, SpyCaught, 1, 2, 2)
	record(t, r, Alliance, 1, 2, 4)
	wantValues(t, r, 1, 2, 100, 70)
	r.Drift(hour)
	wantValues(t, r, 1, 2, 100, 70)
	if got, want := r.RelationCauses(1, 2), []Points{{Alliance, 118}, {LoanDefault, -9}, {SpyCaught, -9}}; !slices.Equal(got, want) {
		t.Errorf("causes = %v, want %v", got, want)
	}

	r = newRelations(t, set, 1, 2)
	record(t, r, EmbassyOpened, 1, 2, 2)
	record(t, r, Gift, 1, 2, 1)
	record(t, r, TreatyBroken, 1, 2, 3)
	wantValues(t, r, 1, 2, -100, 10)
	r.Drift(hour)
	wantValues(t, r, 1, 2, -100, 10)
}

func TestRejected(t *testing.T) {
	r := newRelations(t, testRules(t, nil), 3, 1, 2)
	record(t, r, Gift, 1, 2, 1)
	before := encode(t, r)
	tests := []struct {
		name         string
		cause        Cause
		actor, other world.NationID
		want         error
	}{
		{"unknown cause", "magic", 1, 2, ErrCause},
		{"same nation", Gift, 1, 1, ErrNation},
		{"unknown actor", Gift, 9, 1, ErrNation},
		{"unknown other", Gift, 1, 9, ErrNation},
		{"no nation", Gift, 0, 1, ErrNation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := r.Record(tt.cause, tt.actor, tt.other); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if !bytes.Equal(before, encode(t, r)) {
				t.Error("a rejected cause changed something")
			}
		})
	}
	if _, ok := r.Relation(1, 1); ok || r.RelationCauses(1, 9) != nil {
		t.Error("a pair that does not exist has a relation")
	}
	if _, ok := r.Reputation(9); ok || r.ReputationCauses(9) != nil {
		t.Error("a nation that does not exist has a reputation")
	}
}

func TestNewRelationsErrors(t *testing.T) {
	two := []world.NationID{1, 2}
	tests := []struct {
		name    string
		changes map[string]int64
		nations []world.NationID
		want    error
		text    string
	}{
		{"same nation twice", nil, []world.NationID{2, 1, 2}, ErrNation, "twice"},
		{"no ID", nil, []world.NationID{0, 1}, ErrNation, "without an ID"},
		{"no limit", map[string]int64{"relation_maximum": missing}, two, ErrBalance, "no relation_maximum"},
		{"no start", map[string]int64{"reputation_start": missing}, two, ErrBalance, "no reputation_start"},
		{"no cause", map[string]int64{"relation_gift": missing}, two, ErrBalance, "no relation_gift"},
		{"start below the minimum", map[string]int64{"relation_minimum": 1}, two, ErrBalance, "relation must start"},
		{"start above the maximum", map[string]int64{"reputation_maximum": 69}, two, ErrBalance, "reputation must start"},
		{"no range", map[string]int64{"reputation_minimum": 70, "reputation_maximum": 70}, two, ErrBalance, "reputation must start"},
		{"no drift", map[string]int64{"reputation_drift_hours": 0}, two, ErrBalance, "reputation_drift_hours must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewRelations(testRules(t, tt.changes), tt.nations)
			if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.text) {
				t.Errorf("err = %v, want %v with %q", err, tt.want, tt.text)
			}
		})
	}
}

// TestRandomHistory records random causes among many nations and checks the limits, the sums, the
// symmetry and the saved data all along.
func TestRandomHistory(t *testing.T) {
	set := load(t, os.DirFS("../../../../content"))
	ids := []world.NationID{40, 7, 1, 23, 5, 8}
	r, again := newRelations(t, set, ids...), newRelations(t, set, 1, 5, 7, 8, 23, 40)
	random, err := kernel.NewStream([]byte("a seed that is long enough for a match"), "test/diplomacy")
	if err != nil {
		t.Fatal(err)
	}
	draw := func(n int) int64 {
		t.Helper()
		i, err := random.Int64N(int64(n))
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	for i := range kernel.Tick(3000) {
		cause := causes[draw(len(causes))]
		a, b := ids[draw(len(ids))], ids[draw(len(ids))]
		for _, x := range []*Relations{r, again} {
			if err := x.Record(cause, a, b); (err != nil) != (a == b) {
				t.Fatal(err)
			}
			if i%3 == 0 {
				x.Drift(i / 3 * hour)
			}
		}
		for _, tally := range r.pairs {
			if v := r.relation.value(tally); v < -200 || v > 200 {
				t.Fatalf("relation = %d", v)
			}
		}
		for _, tally := range r.trust {
			if v := r.reputation.value(tally); v < 0 || v > 100 {
				t.Fatalf("reputation = %d", v)
			}
		}
	}
	data := encode(t, r)
	if !bytes.Equal(data, encode(t, again)) {
		t.Error("the same history gave different states")
	}
	restored := newRelations(t, set, ids...)
	if err := restored.UnmarshalBinary(data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, encode(t, restored)) {
		t.Error("saving and loading changed the state")
	}
	for _, a := range ids {
		for _, b := range ids {
			if !reflect.DeepEqual(r.RelationCauses(a, b), restored.RelationCauses(a, b)) {
				t.Errorf("the relation of %d and %d changed", a, b)
			}
		}
	}
}

func TestUnmarshalErrors(t *testing.T) {
	r := newRelations(t, testRules(t, nil), 1, 2)
	record(t, r, Gift, 1, 2, 1)
	before := encode(t, r)
	words := func(list ...int64) (b []byte) {
		for _, n := range list {
			b = binary.BigEndian.AppendUint64(b, uint64(n)) //nolint:gosec // Two's complement.
		}
		return b
	}
	if want := words(2, 1, 2, 0, 0, 1, 7, 10); !bytes.Equal(before, want) {
		t.Fatalf("data = %v, want %v", before, want)
	}
	tests := map[string][]byte{
		"empty":                words(),
		"other count":          words(3, 1, 2, 0, 0, 0),
		"other nations":        words(2, 1, 3, 0, 0, 0),
		"too short":            words(2, 1, 2, 0, 0),
		"part of a number":     words(2, 1, 2, 0, 0, 0)[:47],
		"too long":             words(2, 1, 2, 0, 0, 0, 0),
		"count too large":      words(2, 1, 2, 0, 0, 1<<62),
		"negative count":       words(2, 1, 2, 0, 0, -1),
		"negative cause":       words(2, 1, 2, 0, 0, 1, -1, 5),
		"unknown cause":        words(2, 1, 2, 0, 0, 1, int64(len(causes)), 5),
		"no points":            words(2, 1, 2, 0, 0, 1, 7, 0),
		"causes out of order":  words(2, 1, 2, 0, 0, 2, 7, 5, 6, 5),
		"cause twice":          words(2, 1, 2, 0, 0, 2, 7, 5, 7, 5),
		"relation too high":    words(2, 1, 2, 0, 0, 1, 7, 101),
		"relation too low":     words(2, 1, 2, 0, 0, 1, 7, -101),
		"reputation too high":  words(2, 1, 2, 1, 7, 31, 0, 0),
		"points that overflow": words(2, 1, 2, 0, 0, 2, 7, 1<<51, 8, -1<<51),
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			if err := r.UnmarshalBinary(data); !errors.Is(err, ErrEncoding) {
				t.Errorf("err = %v, want %v", err, ErrEncoding)
			}
			if !bytes.Equal(before, encode(t, r)) {
				t.Error("invalid data changed the relations")
			}
		})
	}
}

func encode(t *testing.T, r *Relations) []byte {
	t.Helper()
	data, err := r.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return data
}
