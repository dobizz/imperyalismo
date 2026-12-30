package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/simulate"
)

// errLimit reports that matches do not keep a limit of the balance.
var errLimit = errors.New("a limit is broken")

func limits(broken []string) error {
	if len(broken) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", errLimit, strings.Join(broken, "; "))
}

func describeBalance(info io.Writer, b *simulate.Balance) {
	for _, g := range append([]simulate.BalanceGroup{b.All}, b.ByLevel...) {
		_, _ = fmt.Fprintf(info, "\nLevel %s, %d matches. The brackets have the 95%% intervals.\n\n", g.Level, g.Matches)
		_, _ = fmt.Fprintln(info, "| Nation | Wins | Matches | Win rate | Limit | Place | Economy | Diplomacy | Military | Total |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
		for _, n := range g.Nations {
			_, _ = fmt.Fprintf(info, "| %s | %d | %d | %s | %s | %.1f | %.0f | %.0f | %.0f | %.0f |\n",
				n.Nation, n.Wins, n.Matches, percent(n.Rate), n.Limit, n.Place, n.Economy, n.Diplomacy, n.Military, n.Total)
		}
		_, _ = fmt.Fprintf(info, "\nThe win rates are %.1f points from even (root mean square). Equal nations would be %.1f by chance.\n", g.Spread, g.Chance)
		_, _ = fmt.Fprintln(info, "\n| Path | Wins | Part of the victories | Limit | By the largest category | Points of the winners | Points of all |\n| --- | --- | --- | --- | --- | --- | --- |")
		for _, p := range g.Paths {
			_, _ = fmt.Fprintf(info, "| %s | %v | %s | %s | %s | %.0f | %.0f |\n", p.Path, p.Wins, percent(p.Rate), p.Limit, percent(p.Largest), p.Winner, p.Average)
		}
	}
	if len(b.Open) > 0 {
		_, _ = fmt.Fprintf(info, "\nNot proven, too few matches to say whether these limits are kept:\n\n- %s\n", strings.Join(b.Open, "\n- "))
	}
	describeLimits(info, b.Broken)
}

func describeExpansion(info io.Writer, e *simulate.Expansion) {
	_, _ = fmt.Fprintf(info, "\n%d seeds, played twice. Without control a nation has %+.0f points (%.0f to %.0f). Measured growth had the better average place in %s of the matches.\n\n",
		e.Seeds, e.Score.Value, e.Score.Least, e.Score.Most, percent(e.Rate))
	_, _ = fmt.Fprintln(info, "| Growth | Place | First | Lost | Economy | Diplomacy | Military | Total | Provinces gained | Provinces lost | Most provinces |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	sides := []struct {
		name string
		of   *simulate.ExpansionSide
	}{{"measured", &e.Measured}, {"uncontrolled", &e.Uncontrolled}}
	for _, x := range sides {
		s := x.of
		_, _ = fmt.Fprintf(info, "| %s | %.1f | %d | %d | %.0f | %.0f | %.0f | %.0f | %.1f | %.1f | %.1f |\n",
			x.name, s.Place, s.Winners, s.Lost, s.Economy, s.Diplomacy, s.Military, s.Total, s.Gained, s.Dropped, s.Most)
	}
	_, _ = fmt.Fprintln(info, "\n| At the end of day | Growth | Provinces | Overextension | Unrest |\n| --- | --- | --- | --- | --- |")
	for _, x := range sides {
		for i, d := range x.of.Days {
			_, _ = fmt.Fprintf(info, "| %d | %s | %.1f | %.0f%% | %.0f |\n", i+1, x.name, d.Provinces, d.Overextension, d.Unrest)
		}
	}
	describeLimits(info, e.Broken)
}

func describeLimits(info io.Writer, broken []string) {
	if len(broken) == 0 {
		_, _ = fmt.Fprintln(info, "\nNo limit is broken.")
		return
	}
	_, _ = fmt.Fprintf(info, "\nBroken limits:\n\n- %s\n", strings.Join(broken, "\n- "))
}

func percent(e simulate.Estimate) string {
	return fmt.Sprintf("%.1f%% (%.1f to %.1f)", e.Value, e.Least, e.Most)
}
