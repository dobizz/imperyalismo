package mcpserver

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	// usualLimit and mostLimit are how many entries a page has, over all its lists.
	usualLimit = 100
	mostLimit  = 200
	// maxPage is how many bytes the entries of a page may have. An entry that is larger comes alone. The protocol sends an answer
	// twice, as text and as data.
	maxPage = 32 << 10
	// macSize is how much of the code in front of a cursor is kept.
	macSize = 16
)

const badCursor = problem("This cursor is not from the last page of the same call. Use the same arguments, or begin again without a cursor.")

// paging is part of the arguments of every tool that returns lists.
type paging struct {
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

func pagingArguments(properties map[string]any) map[string]any {
	properties["cursor"] = map[string]any{"type": "string", "description": "next_cursor of the page before, with the same other arguments"}
	properties["limit"] = map[string]any{"type": "integer", "minimum": 1, "maximum": mostLimit, "description": fmt.Sprintf("most entries of a page, %d if not given", usualLimit)}
	return properties
}

// entry is an element of one of the lists of an answer.
type entry struct {
	list string
	// place is that of the list in the answer, and key that of the entry in the list. Both together are unique.
	place int
	key   string
	value func() any
}

// position is where a page ends. It names the last entry by its key and not by its number, so what comes and goes between two
// calls moves nothing else: an entry that is there all the time is in exactly one page.
type position struct {
	Place int    `json:"p"`
	Key   string `json:"k"`
}

// book is what the cursor of a call belongs to.
type book struct {
	tool, match, user string
	seat              int
	// arguments are all but the cursor and the limit.
	arguments any
}

// cursor returns the text for a position. Whoever has it learns nothing: it has the key of the last entry that the agent got.
// The code in front makes sure that it is used only as it was given out. Even without that it could only choose where to begin
// in what the agent may read anyway, because the lists are made from the view of the seat before anybody looks at the cursor.
func (s *Server) cursor(b book, at position) string {
	text, _ := json.Marshal(at) // A number and a text never fail.
	return base64.RawURLEncoding.EncodeToString(append(s.sign(b, text), text...))
}

func (s *Server) sign(b book, text []byte) []byte {
	bound, _ := json.Marshal([]any{b.tool, b.match, b.user, b.seat, b.arguments, text}) // Arguments came from JSON.
	mac := hmac.New(sha256.New, s.cursorKey)
	_, _ = mac.Write(bound)
	return mac.Sum(nil)[:macSize]
}

// position reads a cursor, and refuses all that this server did not give out for the same call.
func (s *Server) position(b book, cursor string) (at position, err error) {
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(data) < macSize || !hmac.Equal(data[:macSize], s.sign(b, data[macSize:])) {
		return at, badCursor
	}
	if err := json.Unmarshal(data[macSize:], &at); err != nil {
		return at, badCursor
	}
	return at, nil
}

// page adds the next entries to an answer, and next_cursor if there are more.
func (s *Server) page(ctx context.Context, b book, in paging, entries []entry, into map[string]any) error {
	var after *position
	if in.Cursor != "" {
		at, err := s.position(b, in.Cursor)
		if err != nil {
			return err
		}
		after = &at
	}
	order(entries)
	if after != nil {
		at, found := slices.BinarySearchFunc(entries, *after, func(e entry, at position) int {
			return cmp.Or(cmp.Compare(e.place, at.Place), cmp.Compare(e.key, at.Key))
		})
		if found {
			at++
		}
		entries = entries[at:]
	}
	lists := map[string][]json.RawMessage{}
	size := 0
	for i, e := range entries {
		if i%64 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		value, err := json.Marshal(e.value())
		if err != nil {
			return fmt.Errorf("encode %s: %w", e.list, err)
		}
		if size += len(value) + 1; i > 0 && (size > maxPage || i >= cmp.Or(in.Limit, usualLimit)) {
			into["next_cursor"] = s.cursor(b, position{entries[i-1].place, entries[i-1].key})
			break
		}
		lists[e.list] = append(lists[e.list], value)
	}
	for name, list := range lists {
		into[name] = list
	}
	return nil
}

// separator is between the parts of a key. It is lower than whatever is in them.
const separator = "\x1f"

// order sorts entries and gives those with the same key, such as two units of a kind that were last seen on one hex, different
// ones.
func order(entries []entry) {
	slices.SortStableFunc(entries, func(a, b entry) int {
		return cmp.Or(cmp.Compare(a.place, b.place), cmp.Compare(a.key, b.key))
	})
	same := 0
	for i := 1; i < len(entries); i++ {
		first := &entries[i-1-same]
		if entries[i].place != first.place || entries[i].key != first.key {
			same = 0
			continue
		}
		same++
		entries[i].key += fmt.Sprintf("%s%05d", separator, same)
	}
}

// keyOf puts the values of some fields together into a text with the same order.
func keyOf(m protoreflect.Message, fields []string) string {
	key := ""
	for i, name := range fields {
		if i > 0 {
			key += separator
		}
		switch v := m.Get(m.Descriptor().Fields().ByName(protoreflect.Name(name))).Interface().(type) {
		case string:
			key += v
		case bool:
			key += fmt.Sprint(v)
		default: // No key has a sign.
			key += fmt.Sprintf("%020d", v)
		}
	}
	return key
}
