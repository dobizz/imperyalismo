package hostile

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func known() Known {
	return Known{Words: map[string][]string{"province": {"veneto"}, "good": {"grain"}, "nation": {"venice"}}, IDs: []uint64{77}}
}

func TestCheckTarget(t *testing.T) {
	for address, ok := range map[string]bool{
		"127.0.0.1:8080": true, "127.9.9.9:1": true, "[::1]:8080": true, "[::ffff:127.0.0.1]:80": true,
		"10.0.0.1:8080": false, "0.0.0.0:8080": false, "[::]:80": false, "192.0.2.1:443": false,
		"localhost:8080": false, "play.example:443": false, "127.0.0.1": false, "": false, "127.0.0.1.example:80": false,
	} {
		if err := CheckTarget(address); (err == nil) != ok || err != nil && !errors.Is(err, ErrTarget) {
			t.Errorf("CheckTarget(%q) = %v, want ok = %v", address, err, ok)
		}
	}
}

// Every message of the envelope and every command must be there, and every field of each must be tried.
func TestSweepReachesEveryField(t *testing.T) {
	if MaxMessage != kernel.MaxPayload {
		t.Errorf("the largest message has %d bytes now", kernel.MaxPayload)
	}
	kinds := Kinds()
	envelope := (&pb.ClientMessage{}).ProtoReflect().Descriptor().Oneofs().Get(0).Fields().Len()
	commands := (&pb.Command{}).ProtoReflect().Descriptor().Oneofs().Get(0).Fields().Len()
	if len(kinds) != envelope-1+commands || !slices.Contains(kinds, "ping") || !slices.Contains(kinds, "command.move_units") {
		t.Fatalf("%d kinds: %v", len(kinds), kinds)
	}
	f, total := NewForger(1, known()), 0
	for _, kind := range kinds {
		cases := f.Sweep(kind)
		total += len(cases)
		tried := map[protoreflect.FullName]bool{}
		for _, c := range cases {
			if c.Kind != kind || c.What == "" {
				t.Fatalf("%s: %+v", kind, c)
			}
			if size := len(c.Data()); size > MaxMessage {
				t.Errorf("%s, %s: %d bytes", kind, c.What, size)
			}
			note(c.Message.ProtoReflect(), tried)
		}
		name, command, _ := strings.Cut(kind, ".")
		d := c(name, command)
		want(t, d, tried, kind)
	}
	t.Logf("%d messages for %d kinds", total, len(kinds))
}

func c(name, command string) protoreflect.MessageDescriptor {
	d := (&pb.ClientMessage{}).ProtoReflect().Descriptor().Fields().ByName(protoreflect.Name(name)).Message()
	if command != "" {
		d = d.Fields().ByName(protoreflect.Name(command)).Message()
	}
	return d
}

func note(m protoreflect.Message, tried map[protoreflect.FullName]bool) {
	m.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		tried[field.FullName()] = true
		switch {
		case field.Kind() != protoreflect.MessageKind:
		case field.IsList():
			for i := range value.List().Len() {
				note(value.List().Get(i).Message(), tried)
			}
		default:
			note(value.Message(), tried)
		}
		return true
	})
}

func want(t *testing.T, d protoreflect.MessageDescriptor, tried map[protoreflect.FullName]bool, kind string) {
	t.Helper()
	for i := range d.Fields().Len() {
		field := d.Fields().Get(i)
		if !tried[field.FullName()] {
			t.Errorf("%s: %s is never set", kind, field.FullName())
		}
		if field.Kind() == protoreflect.MessageKind {
			want(t, field.Message(), tried, kind)
		}
	}
}

func TestForgerIsRepeatable(t *testing.T) {
	play := func(seed uint64) []byte {
		f := NewForger(seed, Known{})
		f.Learn(known())
		var all []byte
		for _, kind := range Kinds() {
			for _, c := range f.Sweep(kind) {
				all = append(all, c.Data()...)
			}
		}
		for range 500 {
			_, data := f.Garbage(Kinds())
			all = append(append(all, data...), f.Random(Kinds()).Data()...)
		}
		return all
	}
	if !bytes.Equal(play(1), play(1)) {
		t.Error("the same seed gives other messages")
	}
	if bytes.Equal(play(1), play(2)) {
		t.Error("another seed gives the same messages")
	}
}

func TestPlausibleUsesWhatIsKnown(t *testing.T) {
	f := NewForger(1, known())
	m := f.Plausible("command.queue_building").GetCommand()
	if m.GetQueueBuilding().GetProvince() != "veneto" || m.GetQueueBuilding().GetGood() != "grain" || len(m.GetClientCommandId()) != 36 {
		t.Errorf("%v", m)
	}
	if units := f.Plausible("command.stop_units").GetCommand().GetStopUnits().GetUnits(); units[0] != 77 {
		t.Errorf("units %v", units)
	}
	if got := f.Plausible("command.set_demands").GetCommand().GetSetDemands().GetProvinces(); got[0] != "veneto" {
		t.Errorf("provinces %v", got)
	}
}

func TestTextThatIsNotUTF8(t *testing.T) {
	bad := 0
	for _, c := range NewForger(1, known()).Sweep("send_chat") {
		err := proto.Unmarshal(c.Data(), &pb.ClientMessage{})
		if (err == nil) != c.Readable() {
			t.Errorf("%s: reading gives %v", c.What, err)
		}
		if !c.Readable() {
			bad++
		}
	}
	if bad != 2 { // The recipient and the text.
		t.Errorf("%d messages are not UTF-8", bad)
	}
}

func TestGarbageIsMostlyUnreadable(t *testing.T) {
	f, seen, bad := NewForger(1, known()), map[string]bool{}, 0
	for range 1000 {
		what, data := f.Garbage(Kinds())
		seen[what] = true
		if proto.Unmarshal(data, &pb.ClientMessage{}) != nil {
			bad++
		}
	}
	if len(seen) != 5 || bad < 500 {
		t.Errorf("%d of 1000 cannot be read, kinds: %v", bad, seen)
	}
}

func TestUnknownKind(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	NewForger(1, known()).Plausible("cheat")
}

func TestSeeds(t *testing.T) {
	for _, tt := range []struct {
		seed, rounds string
		want         []uint64
	}{
		{"", "", []uint64{1, 2}},
		{"7", "", []uint64{7, 8}},
		{"7", "2", []uint64{7, 8, 9, 10}},
		{"x", "", nil},
		{"", "-1", nil},
	} {
		t.Setenv("HOSTILE_SEED", tt.seed)
		t.Setenv("HOSTILE_ROUNDS", tt.rounds)
		if got, err := Seeds(2); !slices.Equal(got, tt.want) || (err != nil) != (tt.want == nil) {
			t.Errorf("seed %q, rounds %q: %v, %v", tt.seed, tt.rounds, got, err)
		}
	}
}

func TestStudy(t *testing.T) {
	set, err := content.Load(os.DirFS("../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	own := &pb.ViewSnapshot{
		Nation: "venice", Units: []*pb.Unit{{Id: 1, Owner: "venice", Column: 5, Row: 6}, {Id: 2, Owner: "austria"}},
		Market:    &pb.Market{OwnOffers: []*pb.OwnOffer{{Id: 3}}, Offers: []*pb.Offer{{Id: 4}}},
		Economy:   &pb.Economy{Provinces: []*pb.ProvinceEconomy{{Province: "veneto"}}},
		Relations: []*pb.Relation{{Nation: "austria"}},
	}
	k := Study(set, own, &pb.ViewSnapshot{Units: []*pb.Unit{{Id: 5}}})
	for _, id := range []uint64{1, 2, 3, 4, 5, invented} {
		if !slices.Contains(k.IDs, id) {
			t.Errorf("ID %d is not known", id)
		}
	}
	count := func(word, field string) (n int) {
		for _, w := range k.Words[field] {
			if w == word {
				n++
			}
		}
		return n
	}
	if count("austria", "nation") < 10 || count("ming_china", "nation") != 1 || count("veneto", "province") < 10 {
		t.Errorf("austria %d, ming_china %d, veneto %d", count("austria", "nation"), count("ming_china", "nation"), count("veneto", "province"))
	}
	if !slices.Contains(k.Numbers["column"], 5) || !slices.Contains(k.Numbers["row"], 6) {
		t.Error("the place of the unit is not known")
	}
	if len(weigh([]int{1}, nil)) != 1 {
		t.Error("weigh without a favourite")
	}
}

func TestTwins(t *testing.T) {
	f, named := NewForger(1, known()), 0
	for _, kind := range Kinds() {
		if !strings.HasPrefix(kind, "command.") {
			continue
		}
		twins, ok := f.Twins(kind, [2]uint64{11, 22}, [2]string{"hidden_place", "missing_place"})
		first, second := twins[0].GetCommand(), twins[1].GetCommand()
		if first.GetClientCommandId() == second.GetClientCommandId() {
			t.Errorf("%s: both have the same command ID", kind)
		}
		second.ClientCommandId = first.GetClientCommandId()
		if ok == proto.Equal(first, second) {
			t.Errorf("%s: ok = %v, but %v and %v", kind, ok, first, second)
		}
		if ok {
			named++
		}
	}
	twins, _ := f.Twins("command.attack_unit", [2]uint64{11, 22}, [2]string{})
	if x := twins[1].GetCommand().GetAttackUnit(); !slices.Equal(x.GetUnits(), []uint64{22}) || x.GetTarget() != 22 {
		t.Errorf("%v", x)
	}
	if named < 20 {
		t.Errorf("only %d kinds name a thing", named)
	}
}

func TestShuffle(t *testing.T) {
	order := func(seed uint64) []int {
		list := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
		NewForger(seed, known()).Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		return list
	}
	if !slices.Equal(order(1), order(1)) || slices.Equal(order(1), order(2)) {
		t.Errorf("%v, %v and %v", order(1), order(1), order(2))
	}
}
