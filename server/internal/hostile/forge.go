package hostile

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// MaxMessage is the size of the largest message that the server reads, in bytes.
	MaxMessage = 4096
	// commandField is the message that has kinds of its own, and intentions the oneof with them.
	commandField = "command"
	intentions   = "intention"
	idField      = "client_command_id"
	// badText stands for text that is not UTF-8, which no Go program can put into a message. Encode replaces it.
	badText = "\x01not utf-8\x01"
	// manyBytes is about how large a list is made. With all the rest it still fits into a message.
	manyBytes = 3000
	// deepest is how many messages can lie in each other. Nothing in the protocol comes near.
	deepest = 8
)

// Known is what an attacker knows of a match, or makes up. Plausible messages are made of it, so that they get past the
// first checks.
type Known struct {
	// Words holds keys by the name of the field in which they make sense, such as the provinces under "province".
	Words map[string][]string
	// Numbers holds amounts, places and times in the same way.
	Numbers map[string][]int64
	// IDs are those of units and offers.
	IDs []uint64
}

// Forger makes messages. The same seed and knowledge always give the same ones, in the same order.
type Forger struct {
	random *rand.Rand
	known  Known
}

// NewForger returns a Forger.
func NewForger(seed uint64, known Known) *Forger {
	return &Forger{rand.New(rand.NewPCG(seed, 1)), known} //nolint:gosec // An attack must be repeatable.
}

// Learn replaces what the Forger knows.
func (f *Forger) Learn(known Known) { f.known = known }

// Case is a hostile message.
type Case struct {
	// Kind is one of Kinds.
	Kind string
	// What says what is wrong with it.
	What    string
	Message *pb.ClientMessage
}

// Data returns the message as it is sent.
func (c Case) Data() []byte { return Encode(c.Message) }

// Kinds returns the name of every message that a client can send and of every kind of command, as in "ping" and
// "command.move_units", in the order of the protocol.
func Kinds() []string {
	var kinds []string
	fields := (&pb.ClientMessage{}).ProtoReflect().Descriptor().Oneofs().ByName("message").Fields()
	for i := range fields.Len() {
		name := string(fields.Get(i).Name())
		if name != commandField {
			kinds = append(kinds, name)
			continue
		}
		commands := fields.Get(i).Message().Oneofs().ByName(intentions).Fields()
		for j := range commands.Len() {
			kinds = append(kinds, name+"."+string(commands.Get(j).Name()))
		}
	}
	return kinds
}

// CommandID returns a new ID for a command.
func (f *Forger) CommandID() string {
	var id [16]byte
	binary.BigEndian.PutUint64(id[:], f.random.Uint64())
	binary.BigEndian.PutUint64(id[8:], f.random.Uint64())
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

// Plausible returns a message of a kind in which every field has a value that could make sense. It panics if there is no such
// kind.
func (f *Forger) Plausible(kind string) *pb.ClientMessage {
	message := &pb.ClientMessage{}
	name, command, _ := strings.Cut(kind, ".")
	m := f.descend(message.ProtoReflect(), name)
	if command != "" {
		f.descend(m, command)
		m.Set(m.Descriptor().Fields().ByName(idField), protoreflect.ValueOfString(f.CommandID()))
	}
	return message
}

// descend sets a field that holds a message to a plausible one, and returns that.
func (f *Forger) descend(m protoreflect.Message, name string) protoreflect.Message {
	field := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if field == nil {
		panic("no such message: " + name)
	}
	m.Clear(field)
	inner := m.Mutable(field).Message()
	if name != commandField { // The caller fills that in, or it would get an intention that nobody asked for.
		f.fill(inner)
	}
	return inner
}

// fill gives every field of a message a plausible value, and every oneof one of its members.
func (f *Forger) fill(m protoreflect.Message) {
	fields := m.Descriptor().Fields()
	chosen := map[protoreflect.Name]int{} // For lookup only.
	for i := range fields.Len() {
		field := fields.Get(i)
		if one := field.ContainingOneof(); one != nil && !one.IsSynthetic() {
			pick, ok := chosen[one.Name()]
			if !ok {
				pick = f.random.IntN(one.Fields().Len())
				chosen[one.Name()] = pick
			}
			if one.Fields().Get(pick) != field {
				continue
			}
		}
		f.set(m, field)
	}
}

// set gives a field a plausible value.
func (f *Forger) set(m protoreflect.Message, field protoreflect.FieldDescriptor) {
	isMessage := field.Kind() == protoreflect.MessageKind
	switch {
	case field.IsList():
		list := m.Mutable(field).List()
		for range 1 + f.random.IntN(2) {
			if isMessage {
				f.fill(list.AppendMutable().Message())
			} else {
				list.Append(f.value(field))
			}
		}
	case isMessage:
		f.fill(m.Mutable(field).Message())
	default:
		m.Set(field, f.value(field))
	}
}

// value returns a plausible value that is not a message.
func (f *Forger) value(field protoreflect.FieldDescriptor) protoreflect.Value {
	switch field.Kind() {
	case protoreflect.StringKind:
		// Many messages have fields of which only one may be there.
		if words := f.words(field); len(words) > 0 && (field.IsList() || f.random.IntN(5) > 0) {
			return protoreflect.ValueOfString(words[f.random.IntN(len(words))])
		}
		return protoreflect.ValueOfString("")
	case protoreflect.EnumKind:
		values := field.Enum().Values() // The first one means that there is none.
		return protoreflect.ValueOfEnum(values.Get(1 + f.random.IntN(values.Len()-1)).Number())
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(f.random.IntN(2) == 0)
	case protoreflect.Fixed64Kind, protoreflect.Uint64Kind:
		if len(f.known.IDs) > 0 {
			return protoreflect.ValueOfUint64(f.known.IDs[f.random.IntN(len(f.known.IDs))])
		}
	}
	if known := f.known.Numbers[string(field.Name())]; len(known) > 0 {
		return number(field, known[f.random.IntN(len(known))])
	}
	return number(field, f.random.Int64N(6))
}

// words returns the keys for a field, also for one with several of them, such as "provinces".
func (f *Forger) words(field protoreflect.FieldDescriptor) []string {
	name := string(field.Name())
	if words := f.known.Words[name]; len(words) > 0 {
		return words
	}
	return f.known.Words[strings.TrimSuffix(name, "s")]
}

// number makes a number of the kind of a field. One that does not fit wraps around, which is as good as any other.
func number(field protoreflect.FieldDescriptor, n int64) protoreflect.Value {
	switch field.Kind() {
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return protoreflect.ValueOfUint32(uint32(n)) //nolint:gosec // Meant to wrap.
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return protoreflect.ValueOfInt32(int32(n)) //nolint:gosec // Meant to wrap.
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return protoreflect.ValueOfUint64(uint64(n)) //nolint:gosec // Meant to wrap.
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return protoreflect.ValueOfInt64(n)
	}
	panic(fmt.Sprintf("the forger does not know fields like %s", field.FullName()))
}

// numbers are those at which code tends to be wrong: around nothing, around the limits of the types and of the map, and those
// that overflow when they are multiplied by a price or by the 1,000 that make up one unit of a good.
var numbers = []int64{
	0, 1, -1, 1000, 359, 360, 1_000_000, math.MaxInt32, math.MaxInt32 + 1, math.MaxUint32, math.MinInt32,
	math.MaxInt64 / 1000, math.MaxInt64/1000 + 1, math.MaxInt64 / 2, math.MaxInt64, math.MinInt64, math.MinInt64 + 1,
}

// texts are those that no key looks like.
var texts = []struct{ what, text string }{
	{"nothing", ""},
	{"a space", " "},
	{"a key that does not exist", "atlantis"},
	{"a zero byte", "venice\x00"},
	{"SQL", "'; DROP TABLE matches; --"},
	{"a path", "../../../../etc/passwd"},
	{"a format", "%s%n%d"},
	{"text that is hard to read", "\u202e\u200d\ufeff\U0010ffff"},
	{"a long text", strings.Repeat("a", manyBytes)},
	{"no UTF-8", badText},
}

// hostileValues returns what to try in a field that is not a message.
func (f *Forger) hostileValues(field protoreflect.FieldDescriptor) (what []string, values []protoreflect.Value) {
	add := func(name string, value protoreflect.Value) {
		what, values = append(what, name), append(values, value)
	}
	switch field.Kind() {
	case protoreflect.StringKind:
		for _, t := range texts {
			add(t.what, protoreflect.ValueOfString(t.text))
		}
	case protoreflect.BoolKind:
		add("true", protoreflect.ValueOfBool(true))
		add("false", protoreflect.ValueOfBool(false))
	case protoreflect.EnumKind:
		known := field.Enum().Values()
		for i := range known.Len() {
			add(string(known.Get(i).Name()), protoreflect.ValueOfEnum(known.Get(i).Number()))
		}
		for _, n := range []protoreflect.EnumNumber{999, -1, math.MaxInt32, math.MinInt32} {
			add(fmt.Sprintf("the unknown value %d", n), protoreflect.ValueOfEnum(n))
		}
	default:
		seen := map[any]bool{} // For lookup only.
		for _, n := range numbers {
			value := number(field, n)
			if key := value.Interface(); !seen[key] {
				seen[key] = true
				add(value.String(), value)
			}
		}
		if field.Kind() == protoreflect.Fixed64Kind {
			add("an invented ID", protoreflect.ValueOfUint64(f.random.Uint64()))
		}
	}
	return what, values
}

// Sweep returns a message for every hostile value of every field of a kind. All other fields are plausible, so that the one
// that is wrong is reached. Every member of every oneof has its turn, and so has none.
func (f *Forger) Sweep(kind string) []Case {
	name, command, _ := strings.Cut(kind, ".")
	at := place{f: f, kind: kind, path: []step{{name: protoreflect.Name(name)}}}
	outer := (&pb.ClientMessage{}).ProtoReflect().Descriptor().Fields().ByName(at.path[0].name).Message()
	if command != "" {
		at.path = append(at.path, step{name: protoreflect.Name(command)})
		outer = outer.Fields().ByName(protoreflect.Name(command)).Message()
	}
	at.add("nothing in it", func(m protoreflect.Message, field protoreflect.FieldDescriptor) {
		m.Set(field, m.NewField(field))
	})
	at.message(outer)
	return at.cases
}

// step is one field on the way from the envelope to a field deep inside.
type step struct {
	name protoreflect.Name
	list bool // Goes on with the first element.
}

// place walks through all fields of a kind and collects the cases.
type place struct {
	f     *Forger
	kind  string
	path  []step
	cases []Case
}

// add makes a plausible message, goes along the path and lets change spoil the last field on it.
func (p *place) add(what string, change func(protoreflect.Message, protoreflect.FieldDescriptor)) {
	message := p.f.Plausible(p.kind)
	m := message.ProtoReflect()
	var names []string
	for i, s := range p.path {
		field := m.Descriptor().Fields().ByName(s.name)
		names = append(names, string(s.name))
		if i == len(p.path)-1 {
			change(m, field)
			break
		}
		if !m.Has(field) { // Another member of a oneof was there, or a list may be empty.
			p.f.set(m, field)
		}
		if s.list {
			m = m.Mutable(field).List().Get(0).Message()
		} else {
			m = m.Mutable(field).Message()
		}
	}
	p.cases = append(p.cases, Case{p.kind, strings.Join(names, ".") + ": " + what, message})
}

func (p *place) message(d protoreflect.MessageDescriptor) {
	if len(p.path) > deepest {
		panic("the messages have no end: " + string(d.FullName()))
	}
	for i := range d.Fields().Len() {
		field := d.Fields().Get(i)
		p.path = append(p.path, step{field.Name(), field.IsList()})
		p.field(field)
		p.path = p.path[:len(p.path)-1]
	}
}

func (p *place) field(field protoreflect.FieldDescriptor) {
	// For a oneof this leaves it without any member.
	p.add("left out", func(m protoreflect.Message, field protoreflect.FieldDescriptor) { m.Clear(field) })
	isMessage := field.Kind() == protoreflect.MessageKind
	if field.IsList() {
		p.add("the same again and again", func(m protoreflect.Message, field protoreflect.FieldDescriptor) {
			list := m.Mutable(field).List()
			if list.Len() == 0 {
				p.f.set(m, field)
			}
			first := list.Get(0)
			for range manyBytes / sizeOf(field, first) {
				list.Append(first)
			}
		})
		p.add("many different", func(m protoreflect.Message, field protoreflect.FieldDescriptor) {
			list := m.Mutable(field).List()
			for size := 0; size < manyBytes-100; {
				var next protoreflect.Value
				if isMessage {
					next = list.NewElement()
					p.f.fill(next.Message())
				} else if next = p.f.value(field); field.Kind() == protoreflect.Fixed64Kind {
					next = protoreflect.ValueOfUint64(p.f.random.Uint64())
				}
				size += sizeOf(field, next)
				list.Append(next)
			}
		})
	}
	if isMessage {
		p.add("nothing in it", func(m protoreflect.Message, field protoreflect.FieldDescriptor) {
			if field.IsList() {
				m.Mutable(field).List().AppendMutable()
				return
			}
			m.Set(field, m.NewField(field))
		})
		p.message(field.Message())
		return
	}
	names, values := p.f.hostileValues(field)
	for i, value := range values {
		p.add(names[i], func(m protoreflect.Message, field protoreflect.FieldDescriptor) {
			if field.IsList() {
				m.Mutable(field).List().Append(value)
				return
			}
			m.Set(field, value)
		})
	}
}

// sizeOf returns about how many bytes an element of a list takes in a message, at least 1.
func sizeOf(field protoreflect.FieldDescriptor, element protoreflect.Value) int {
	switch field.Kind() {
	case protoreflect.MessageKind:
		return 3 + proto.Size(element.Message().Interface())
	case protoreflect.StringKind:
		return 3 + len(element.String())
	}
	return 10
}

// Random returns a message of a random kind with several things wrong with it at once, or none. It is never too large.
func (f *Forger) Random(kinds []string) Case {
	kind := kinds[f.random.IntN(len(kinds))]
	for {
		message := f.Plausible(kind)
		var wrong []string
		f.spoil(message.ProtoReflect(), &wrong)
		if proto.Size(message) <= MaxMessage {
			return Case{kind, "random: " + strings.Join(wrong, ", "), message}
		}
	}
}

// spoil changes about one in six of the fields that have a value to a hostile one.
func (f *Forger) spoil(m protoreflect.Message, wrong *[]string) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		switch {
		case !m.Has(field) || field.Name() == idField:
		case field.Kind() == protoreflect.MessageKind && field.IsList():
			for j := range m.Get(field).List().Len() {
				f.spoil(m.Get(field).List().Get(j).Message(), wrong)
			}
		case field.Kind() == protoreflect.MessageKind:
			f.spoil(m.Mutable(field).Message(), wrong)
		case f.random.IntN(6) == 0:
			names, values := f.hostileValues(field)
			pick := f.random.IntN(len(values))
			if names[pick] == "no UTF-8" { // That would hide all the rest, because nobody can read the message.
				continue
			}
			*wrong = append(*wrong, string(field.Name())+": "+names[pick])
			if field.IsList() {
				m.Mutable(field).List().Append(values[pick])
			} else {
				m.Set(field, values[pick])
			}
		}
	}
}

// Twins returns two messages of a kind that are the same but for one thing: wherever the first one names a unit, an offer or a
// province, the second one has the other of the two IDs, or of the two keys. So the first can be about what is hidden and the
// second about what does not exist. ok is false for a kind that names nothing like that.
func (f *Forger) Twins(kind string, ids [2]uint64, provinces [2]string) (twins [2]*pb.ClientMessage, ok bool) {
	twins[0] = f.Plausible(kind)
	twins[1], _ = proto.Clone(twins[0]).(*pb.ClientMessage)
	for i, m := range twins {
		ok = name(m.ProtoReflect(), protoreflect.ValueOfUint64(ids[i]), protoreflect.ValueOfString(provinces[i]))
	}
	twins[1].GetCommand().ClientCommandId = f.CommandID()
	return twins, ok
}

// name replaces all IDs and provinces in a message, and reports whether there were any.
func name(m protoreflect.Message, id, province protoreflect.Value) (found bool) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		value := id
		switch {
		case field.Kind() == protoreflect.MessageKind:
			if m.Has(field) && !field.IsList() {
				found = name(m.Mutable(field).Message(), id, province) || found
			}
			continue
		case field.Kind() == protoreflect.Fixed64Kind:
		case field.Kind() == protoreflect.StringKind && strings.TrimSuffix(string(field.Name()), "s") == "province":
			value = province
		default:
			continue
		}
		if !m.Has(field) && field.ContainingOneof() != nil {
			continue
		}
		found = true
		if field.IsList() {
			m.Clear(field)
			m.Mutable(field).List().Append(value)
		} else {
			m.Set(field, value)
		}
	}
	return found
}

// Shuffle puts n things in another order, as [rand.Shuffle] does.
func (f *Forger) Shuffle(n int, swap func(i, j int)) { f.random.Shuffle(n, swap) }

// Encode returns the bytes of a message.
func Encode(message *pb.ClientMessage) []byte {
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	if err != nil {
		panic(fmt.Sprintf("a forged message cannot be written: %v", err)) // Only text that is not UTF-8 can do that.
	}
	return bytes.ReplaceAll(data, []byte(badText), bytes.Repeat([]byte{0xff}, len(badText)))
}

// Readable reports whether a message can be read at all: whether all its text is UTF-8.
func (c Case) Readable() bool {
	return !bytes.Contains(c.Data(), bytes.Repeat([]byte{0xff}, len(badText)))
}

// Garbage returns bytes that are not a message, or one with a mistake somewhere: noise, a part of a message, one with changed
// bytes, and one that promises more than it has. Some of them can be read all the same.
func (f *Forger) Garbage(kinds []string) (what string, data []byte) {
	data = Encode(f.Plausible(kinds[f.random.IntN(len(kinds))]))
	switch f.random.IntN(5) {
	case 0:
		data = make([]byte, 1+f.random.IntN(200))
		for i := range data {
			data[i] = byte(f.random.Uint32()) //nolint:gosec // Any byte will do.
		}
		return "noise", data
	case 1:
		return "a part of a message", data[:f.random.IntN(len(data))]
	case 2:
		for range 1 + f.random.IntN(4) {
			data[f.random.IntN(len(data))] ^= 1 << f.random.IntN(8)
		}
		return "a message with changed bits", data
	case 3:
		return "a length without an end", append(data, 0x12, 0xff, 0xff, 0xff, 0xff, 0x7f)
	}
	// A group that opens and never closes, deeper than any reader should follow.
	return "groups in groups", bytes.Repeat([]byte{0x7b}, 1000)
}
