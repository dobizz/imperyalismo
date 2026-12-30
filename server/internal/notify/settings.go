package notify

import (
	"errors"
	"slices"
	"time"
	_ "time/tzdata" // The server may run where there is no database of time zones.

	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/vision"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

// kinds are all that a player can choose, in the order in which a message has them, with what they are about.
var kinds = []struct {
	key, words string
	entries    []vision.EntryKind
}{
	{
		store.AlertWar, "Wars, notices of war and calls to arms",
		[]vision.EntryKind{vision.WarDeclared, vision.WarNotice, vision.WarJoined, vision.CallWaiting},
	},
	{store.AlertSiege, "Sieges of your towns", []vision.EntryKind{vision.CapitalBesieged, vision.TownBesieged}},
	{store.AlertInsolvency, "Insolvency and bankruptcy", []vision.EntryKind{vision.Insolvency, vision.Bankruptcy}},
	{store.AlertProposal, "Proposals and questions that wait for your answer", []vision.EntryKind{vision.ProposalWaiting, vision.HistoryQuestion}},
}

// count returns how many events of each chosen kind there are.
func count(news match.News, chosen []string) map[string]int64 {
	counts := map[string]int64{}
	for _, k := range kinds {
		if !slices.Contains(chosen, k.key) {
			continue
		}
		for _, entry := range k.entries {
			if n := news[entry]; n > 0 {
				counts[k.key] += n
			}
		}
	}
	return counts
}

func sum(counts map[string]int64) (total int64) {
	for _, n := range counts {
		total += n
	}
	return total
}

var errSettings = errors.New("invalid alert settings")

const minutesPerDay = 24 * 60

// check returns settings from a client in their usual form, or errSettings.
func check(a store.AlertSettings) (store.AlertSettings, error) {
	for _, list := range []*[]string{&a.Email, &a.Browser} {
		chosen := []string{}
		for _, k := range kinds {
			if slices.Contains(*list, k.key) {
				chosen = append(chosen, k.key)
			}
		}
		if len(chosen) != len(*list) { // Something unknown, or twice the same.
			return a, errSettings
		}
		*list = chosen
	}
	if q := a.Quiet; q != nil && (q.From < 0 || q.From >= minutesPerDay || q.Until < 0 || q.Until >= minutesPerDay || q.From == q.Until) {
		return a, errSettings
	}
	if _, err := zone(a.TimeZone); err != nil {
		return a, errSettings
	}
	return a, nil
}

// zone finds a time zone by its name. That of the server is none that a player could mean.
func zone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || len(name) > 64 {
		return nil, errSettings
	}
	return time.LoadLocation(name)
}

// isQuiet reports whether a time is in the quiet hours. It goes by what a clock on the wall of the player shows. So an hour that
// the clock skips in spring is no part of them, and one that it repeats in autumn is quiet both times.
func isQuiet(a store.AlertSettings, now time.Time) bool {
	if a.Quiet == nil {
		return false
	}
	where, err := zone(a.TimeZone)
	if err != nil { // It was checked, so this server lacks a zone that another one has. Rather too quiet than too loud.
		return true
	}
	hour, minute, _ := now.In(where).Clock()
	at, from, until := hour*60+minute, a.Quiet.From, a.Quiet.Until
	if from < until {
		return from <= at && at < until
	}
	return at >= from || at < until
}

// quietFor returns how long the quiet hours still last, or 0 outside them.
func quietFor(a store.AlertSettings, now time.Time) time.Duration {
	end := now
	for minute := 0; isQuiet(a, end) && minute < 2*minutesPerDay; minute++ {
		end = end.Truncate(time.Minute).Add(time.Minute) // All zones of today differ from UTC by whole minutes.
	}
	return end.Sub(now)
}
