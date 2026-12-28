package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"runtime/pprof"
	"strings"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

// options are the flags.
type options struct {
	simulate.Options
	profile string
	// results is the file that keeps each match at once, or empty.
	results string
	// compare has the lower and the higher level, or nothing. The higher one must win at least so many percent.
	compare []string
	least   float64
	// leanings compares nations with and without their leaning.
	leanings bool
	// balance counts victories by nation and path, and expansion compares growth with and without control. Both fail if a limit is
	// broken.
	balance, expansion bool
}

func run(ctx context.Context, contentDir string, args []string, out, info io.Writer) (err error) {
	o, err := parse(args, info)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(contentDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if o.Content, err = content.Load(root.FS()); err != nil {
		return err
	}
	if o.profile != "" {
		file, err := os.Create(o.profile)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		if err := pprof.StartCPUProfile(file); err != nil {
			return err
		}
		defer pprof.StopCPUProfile()
	}

	began, done, ticks := time.Now(), 0, kernel.Tick(0)
	if o.results != "" {
		program, err := version()
		if err != nil {
			return err
		}
		if o.Results, err = simulate.OpenResults(o.results, program, &o.Options); err != nil {
			return err
		}
		defer func() { err = errors.Join(err, o.Results.Close()) }()
		done = o.Results.Done()
		_, _ = fmt.Fprintf(info, "%d of %d matches are in %s already\n", done, o.Matches, o.results)
	}
	before := done
	o.Watch = func(m simulate.Match) {
		done, ticks = done+1, ticks+m.Tick
		_, _ = fmt.Fprintf(info, "%d of %d: seed %d, winner %s by %s after %.2f days, %s\n",
			done, o.Matches, m.Seed, m.Winner, m.EndedBy, days(m.Tick), speed(m.Tick, m.Took))
	}
	matches, err := simulate.Run(ctx, o.Options)
	if matches == nil { // Nothing has run.
		return err
	}
	_, _ = fmt.Fprintf(info, "%d matches, %d at a time: %.2f days, %s\n", done-before, o.Parallel, days(ticks), speed(ticks, time.Since(began)))
	results := struct {
		Matches    []simulate.Match     `json:"matches"`
		Comparison *simulate.Comparison `json:"comparison,omitempty"`
		Leanings   *simulate.Leanings   `json:"leanings,omitempty"`
		Balance    *simulate.Balance    `json:"balance,omitempty"`
		Expansion  *simulate.Expansion  `json:"expansion,omitempty"`
	}{Matches: matches}
	if o.compare != nil {
		c := simulate.Compare(matches, o.compare[0], o.compare[1])
		results.Comparison = &c
		describe(info, &c)
		if err == nil && c.Rate < o.least {
			err = fmt.Errorf("%w: %s beat %s in %v%% of the matches, at least %v%% are needed", errRate, c.High.Level, c.Low.Level, c.Rate, o.least)
		}
	}
	if o.leanings {
		l := simulate.CompareLeanings(o.Content, matches)
		results.Leanings = &l
		describeLeanings(info, &l)
	}
	if o.balance {
		b := simulate.MeasureBalance(matches)
		results.Balance = &b
		describeBalance(info, &b)
		err = errors.Join(err, limits(b.Broken))
	}
	if o.expansion {
		e := simulate.CompareExpansion(matches)
		results.Expansion = &e
		describeExpansion(info, &e)
		err = errors.Join(err, limits(e.Broken))
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return errors.Join(err, encoder.Encode(results))
}

// version names the code of this program: it is the hash of the file that runs, so that it also changes with code that is
// not committed.
func version() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	file, err := os.Open(path) //nolint:gosec // This program.
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

var errRate = errors.New("the higher level is not good enough")

func describe(info io.Writer, c *simulate.Comparison) {
	_, _ = fmt.Fprintf(info, "%s beat %s in %v of %d matches: %v%%, from %v%% to %v%% with a confidence of 95%%\n",
		c.High.Level, c.Low.Level, c.High.Wins, c.Matches, c.Rate, c.Least, c.Most)
	for _, s := range []simulate.Side{c.High, c.Low} {
		_, _ = fmt.Fprintf(info, "%-6s  place %.1f, first in %d, score %.0f = economy %.0f + diplomacy %.0f + military %.0f, %d lost, %.0f orders a match, %.0f refused\n",
			s.Level, s.Place, s.Winners, s.Total, s.Economy, s.Diplomacy, s.Military, s.Lost, s.Orders, s.Refused)
	}
}

func describeLeanings(info io.Writer, l *simulate.Leanings) {
	_, _ = fmt.Fprintf(info, "%d seeds, played twice: the nations with their leaning had the better average place in %v%% of the matches (%v to %v), and the winner in %v%% (%v to %v)\n",
		l.Seeds, l.Rate.Value, l.Rate.Least, l.Rate.Most, l.Winners.Value, l.Winners.Least, l.Winners.Most)
	for _, x := range append([]simulate.Leaning{l.All}, l.ByLeaning...) {
		_, _ = fmt.Fprintf(info, "%-9s  %d pairs, better with it in %v%% (%v to %v), place %+.2f (%v to %v), score %+.0f (%.0f to %.0f) of %.0f\n", x.Kind, x.Pairs,
			x.Rate.Value, x.Rate.Least, x.Rate.Most, x.Place.Change.Value, x.Place.Change.Least, x.Place.Change.Most,
			x.Score.Change.Value, x.Score.Change.Least, x.Score.Change.Most, x.Score.Without)
		for _, c := range x.Choices {
			if c.Change.Least > 0 || c.Change.Most < 0 { // Beyond chance.
				_, _ = fmt.Fprintf(info, "    %-12s  %v with it, %v without\n", c.Name, c.With, c.Without)
			}
		}
	}
	_, _ = fmt.Fprintf(info, "%-9s  %-6s  %5s  %13s  %6s  %14s  %7s  %s\n", "leaning", "level", "pairs", "score without", "change", "standard error", "percent", "first without and with")
	for _, c := range l.Cells {
		_, _ = fmt.Fprintf(info, "%-9s  %-6s  %5d  %13.0f  %+6.0f  %14.0f  %+7.1f  %d and %d\n", c.Kind, c.Level, c.Pairs, c.Without, c.Change, c.Error, c.Percent, c.FirstWithout, c.FirstWith)
	}
}

func days(ticks kernel.Tick) float64 { return float64(ticks) / float64(simulate.TicksPerDay) }

func speed(ticks kernel.Tick, took time.Duration) string {
	return fmt.Sprintf("%.1f days a minute in %s", days(ticks)/took.Minutes(), took.Round(time.Millisecond))
}

func parse(args []string, info io.Writer) (options, error) {
	var o options
	flags := flag.NewFlagSet("simulate", flag.ContinueOnError)
	flags.SetOutput(info)
	flags.Uint64Var(&o.Seed, "seed", 1, "seed of the first match; it counts up for the others")
	flags.IntVar(&o.Matches, "matches", 1, "number of matches")
	flags.Int64Var(&o.Days, "days", 7, "length of a match: 7, 14 or 30 days")
	hours := flags.Float64("hours", 0, "end the matches after so many hours, at the pace of their length; 0 plays all of it")
	seats := flags.String("seats", "", "nation:level for each seat, separated by commas; without the nation it is drawn, as in france:hard,:easy")
	nations := flags.Int("nations", kernel.MaxSeats, "number of nations, drawn from the seed; not together with -seats")
	levels := flags.String("levels", "medium", "levels of the drawn nations, separated by commas and repeated: easy, medium, hard, insane")
	compare := flags.String("compare", "", "two levels, the lower one first, as in easy,medium: half of the nations get each, every seed is played twice with the levels swapped, and the results say who is better; instead of -levels and -seats")
	flags.Float64Var(&o.least, "least", 0, "fail if the higher level of -compare wins a smaller part of the matches, in percent")
	flags.BoolVar(&o.leanings, "leanings", false, "let every other nation play without its leaning, play every seed twice with that swapped, and say what the leanings do; each two seats in a row have the same level")
	oneLevel := flags.Bool("one-level", false, "give all nations of a match the same level: those of -levels in turn, from match to match")
	flags.BoolVar(&o.balance, "balance", false, "say how often each nation and each path wins, and fail if a limit is broken, see tests/balance/README.md")
	flags.BoolVar(&o.expansion, "expansion", false, "let every other nation expand without control, play every seed twice with that swapped, say how they do, and fail if that is better than measured growth")
	flags.IntVar(&o.Parallel, "parallel", max(1, runtime.NumCPU()/2), "matches at a time; they give the same results whatever it is")
	flags.StringVar(&o.results, "results", "", "keep each match in this file as soon as it is over, and do not play those that it has already; it must be from the same options, content and program")
	flags.StringVar(&o.profile, "cpuprofile", "", "write a CPU profile to this file")
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	if flags.NArg() > 0 {
		return o, fmt.Errorf("%q is not a flag", flags.Arg(0))
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["seats"] && (given["nations"] || given["levels"]) {
		return o, errors.New("-seats cannot go together with -nations or -levels")
	}
	if given["compare"] {
		if o.compare = strings.Split(strings.ReplaceAll(*compare, " ", ""), ","); len(o.compare) != 2 || o.compare[0] == o.compare[1] || given["seats"] || given["levels"] {
			return o, errors.New("-compare needs two different levels, without -seats and -levels")
		}
		o.Mirrored, *levels = true, *compare
	} else if given["least"] {
		return o, errors.New("-least needs -compare")
	}
	if o.leanings {
		if given["compare"] || given["seats"] {
			return o, errors.New("-leanings cannot go together with -compare or -seats")
		}
		o.Mirrored = true
	}
	if o.expansion {
		if o.leanings || o.balance || given["compare"] {
			return o, errors.New("-expansion cannot go together with -balance, -leanings or -compare")
		}
		o.Mirrored = true
	}
	if *oneLevel && (o.leanings || given["compare"] || given["seats"]) {
		return o, errors.New("-one-level cannot go together with -leanings, -compare or -seats")
	}
	if given["hours"] {
		end := math.Round(*hours * float64(kernel.Governance))
		if !(end >= 1 && end <= float64(o.Days)*float64(simulate.TicksPerDay)) { // Not a number either.
			return o, fmt.Errorf("-hours %v: a match of %d days ends after more than 0 and at most %d hours", *hours, o.Days, o.Days*24)
		}
		o.EndTick = kernel.Tick(end)
	}
	if given["seats"] {
		for i, text := range strings.Split(*seats, ",") {
			nation, level, ok := strings.Cut(strings.TrimSpace(text), ":")
			if !ok {
				return o, fmt.Errorf("-seats: %q is not like nation:level", text)
			}
			o.Seats = append(o.Seats, simulate.Seat{Nation: nation, Level: level, Neutral: o.expansion, Uncontrolled: o.expansion && i%2 == 1})
		}
		return o, nil
	}
	if *nations < 1 || *nations > kernel.MaxSeats {
		return o, fmt.Errorf("-nations %d: there can be from 1 to %d", *nations, kernel.MaxSeats)
	}
	list := strings.Split(*levels, ",")
	for i := range list {
		list[i] = strings.TrimSpace(list[i])
	}
	for i := range *nations {
		switch {
		case o.leanings:
			o.Seats = append(o.Seats, simulate.Seat{Level: list[i/2%len(list)], Neutral: i%2 == 1})
		case o.expansion:
			o.Seats = append(o.Seats, simulate.Seat{Level: list[i/2%len(list)], Neutral: true, Uncontrolled: i%2 == 1})
		default:
			o.Seats = append(o.Seats, simulate.Seat{Level: list[i%len(list)]})
		}
	}
	if *oneLevel {
		o.InTurn = list
	}
	return o, nil
}
