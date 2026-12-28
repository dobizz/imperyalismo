package simulate

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// ErrResults reports a file of results that cannot be continued. The text says why.
var ErrResults = errors.New("the file with results cannot be continued")

// Results is a file that keeps each match as soon as it is over, so that a run which was stopped can go on. Its first
// line says what the matches are, and each other line has one of them.
type Results struct {
	file *os.File
	// done has the matches of the file by their number from 0.
	done map[int]Match
}

// header is the first line. Results may be continued only if all of it is the same, because then the missing matches
// are those that the first run would have played.
type header struct {
	Format   int         `json:"format"`
	Program  string      `json:"program"`
	Content  string      `json:"content"`
	Seed     uint64      `json:"seed"`
	Matches  int         `json:"matches"`
	Days     int64       `json:"days"`
	EndTick  kernel.Tick `json:"end_tick"`
	Seats    []seat      `json:"seats"`
	InTurn   []string    `json:"in_turn"`
	Mirrored bool        `json:"mirrored"`
}

type seat struct {
	Nation       string `json:"nation,omitempty"`
	Level        string `json:"level"`
	Neutral      bool   `json:"neutral,omitempty"`
	Uncontrolled bool   `json:"uncontrolled,omitempty"`
}

// line is a match in the file.
type line struct {
	Number int   `json:"number"`
	Match  Match `json:"match"`
}

// OpenResults opens a file of results for the matches of o, or makes it. It refuses one that was made with other
// options, content or another program, which is any text that changes with the code. Half a line at the end, from a
// run that was killed, is dropped. Close the results after the run.
func OpenResults(path, program string, o *Options) (_ *Results, err error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	h := header{
		Format: 1, Program: program, Content: hex.EncodeToString(o.Content.Hash[:]), Seed: o.Seed, Matches: o.Matches,
		Days: o.Days, EndTick: o.end(), InTurn: o.InTurn, Mirrored: o.Mirrored,
	}
	for _, s := range o.Seats {
		if s.Brain != nil {
			return nil, fmt.Errorf("%w: it cannot say which brain a seat has", ErrResults)
		}
		h.Seats = append(h.Seats, seat{Nation: s.Nation, Level: s.Level, Neutral: s.Neutral, Uncontrolled: s.Uncontrolled})
	}
	want, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644) //nolint:gosec // The results are no secret, and the path is the caller's.
	if err != nil {
		return nil, err
	}
	r := &Results{file: file, done: map[int]Match{}}
	defer func() {
		if err != nil {
			_ = file.Close()
		}
	}()
	text, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	if len(text) == 0 {
		return r, r.write(want)
	}
	first, rest, ok := bytes.Cut(text, []byte("\n"))
	if !ok || !bytes.Equal(first, want) {
		return nil, fmt.Errorf("%w: %s is from other options, content or another version of the program; choose another file or delete it", ErrResults, path)
	}
	whole := bytes.LastIndexByte(rest, '\n') + 1
	for text := range bytes.Lines(rest[:whole]) {
		var l line
		if err := json.Unmarshal(text, &l); err != nil {
			return nil, fmt.Errorf("%w: %s has a broken line: %w", ErrResults, path, err)
		}
		seed, mirrored := o.number(l.Number)
		if l.Number < 0 || l.Number >= o.Matches || l.Match.Seed != seed || l.Match.Mirrored != mirrored {
			return nil, fmt.Errorf("%w: %s has a match %d with the seed %d, which does not belong there", ErrResults, path, l.Number, l.Match.Seed)
		}
		r.done[l.Number] = l.Match
	}
	end := int64(len(first) + 1 + whole)
	if err := file.Truncate(end); err != nil {
		return nil, err
	}
	_, err = file.Seek(end, io.SeekStart)
	return r, err
}

// Done is how many matches the file had when it was opened.
func (r *Results) Done() int { return len(r.done) }

// Close closes the file.
func (r *Results) Close() error { return r.file.Close() }

// add keeps a match that is over, also if the computer fails right after it.
func (r *Results) add(number int, m Match) error {
	text, err := json.Marshal(line{Number: number, Match: m})
	if err != nil {
		return err
	}
	return r.write(text)
}

func (r *Results) write(text []byte) error {
	if _, err := r.file.Write(append(text, '\n')); err != nil {
		return err
	}
	return r.file.Sync()
}
