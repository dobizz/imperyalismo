package mcpserver

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/mcpserver/mcptest"
)

// What a tool shows of a term or a rule can be sent back, and then means the same. Every kind of term and rule comes up, so a
// new one with a field that parse cannot read fails here.
func TestWhatIsShownCanBeSent(t *testing.T) {
	t.Parallel()
	for _, empty := range []proto.Message{&pb.TreatyTerm{}, &pb.PutRule{}} {
		kinds := empty.ProtoReflect().Descriptor().Oneofs().Get(0).Fields()
		for i := range kinds.Len() * 50 {
			want := empty.ProtoReflect().New()
			mcptest.Random(random(uint64(i)), want.Mutable(kinds.Get(i%kinds.Len())).Message()) //nolint:gosec // Small.
			data, err := json.Marshal(plain(want))
			if err != nil {
				t.Fatal(err)
			}
			got := empty.ProtoReflect().New()
			if err := parse(got, data, "it"); err != nil {
				t.Fatalf("%s: %v", data, err)
			}
			// Parts that say nothing are not shown, so that what is shown of both is compared.
			if again, _ := json.Marshal(plain(got)); string(again) != string(data) {
				t.Fatalf("shown %s, sent back %s", data, again)
			}
		}
	}
}

func TestWhatCannotBeSent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ json, want string }{
		{`null`, "term must be an object"},
		{`[]`, "term must be an object"},
		{`{"ransom":{}}`, "a field that is not known"},
		{`{"embassy":{},"alliance":{}}`, "can have only one"},
		{`{"embassy":null}`, "term.embassy must be an object"},
		{`{"embassy":{"hours":"24"}}`, "term.embassy.hours must be a whole number"},
		{`{"embassy":{"hours":null}}`, "must be a whole number"},
		{`{"embassy":{"hours":1.5}}`, "must be a whole number"},
		{`{"embassy":{"hours":-1}}`, "must be a number in range"},
		{`{"embassy":{"hours":4294967296}}`, "must be a number in range"},
		{`{"annexation":{"vassal":1}}`, "term.annexation.vassal must be text"},
		{`{"annexation":{"vassal":"me"}}`, "one of the names"},
		{`{"annexation":{"vassal":"unspecified"}}`, "one of the names"},
	} {
		err := parse((&pb.TreatyTerm{}).ProtoReflect(), []byte(c.json), "term")
		var told problem
		if !errors.As(err, &told) || !strings.Contains(string(told), c.want) {
			t.Errorf("%s: %v, want %q", c.json, err, c.want)
		}
	}
	for _, c := range []struct {
		into       proto.Message
		json, want string
	}{
		{&pb.PutRule{}, `{"on":"yes"}`, "must be true or false"},
		{&pb.MoveUnits{}, `{"units":7}`, "must be a list"},
		{&pb.PostOffer{}, `{"partners":[7]}`, "rule.partners[0] must be text"},
		{&pb.MoveUnits{}, `{"units":[7]}`, "an argument cannot be a fixed64"}, // The tools take IDs as text.
	} {
		if err := parse(c.into.ProtoReflect(), []byte(c.json), "rule"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.json, err, c.want)
		}
	}
}
