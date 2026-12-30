package notify

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	subject = "Imperyalismo: something happened while you were away"
	// mostMatches is how many matches a message lists, and mostCount the largest number in it.
	mostMatches = 5
	mostCount   = 99
)

// part is what a message says about one match.
type part struct {
	match  store.MatchID
	counts map[string]int64
}

// Message is an email in plain text.
type Message struct {
	To, Subject, Text string
	// StopURL is the page that turns off all emails without signing in.
	StopURL string
}

// compose writes the message about some matches. It has only our own words, numbers and links: no name of a nation, a place, a
// player or a match, because those say how the player stands to whoever reads the mail, and players choose some of them.
func compose(publicURL string, to store.AlertRecipient, parts []part) Message {
	var b strings.Builder
	b.WriteString("This happened to your nations in Imperyalismo while you were away.\n")
	slices.SortFunc(parts, func(a, b part) int {
		return cmp.Or(cmp.Compare(sum(b.counts), sum(a.counts)), cmp.Compare(a.match, b.match))
	})
	for _, p := range parts[:min(len(parts), mostMatches)] {
		b.WriteString("\n")
		for _, k := range kinds {
			if n := p.counts[k.key]; n > mostCount {
				fmt.Fprintf(&b, "- %s: more than %d\n", k.words, mostCount)
			} else if n > 0 {
				fmt.Fprintf(&b, "- %s: %d\n", k.words, n)
			}
		}
		fmt.Fprintf(&b, "%s/match/%s\n", publicURL, p.match)
	}
	if more := len(parts) - mostMatches; more > 0 {
		fmt.Fprintf(&b, "\nMatches with more news: %d\n", more)
	}
	stop := publicURL + "/alerts/stop#" + to.StopToken // Browsers do not send what is behind the "#", so no log has it.
	fmt.Fprintf(&b, "\nYou get this because you chose it. Change what you get:\n%s/account\nStop all of these emails, without signing in:\n%s\n", publicURL, stop)
	return Message{To: to.Address, Subject: subject, Text: b.String(), StopURL: stop}
}
