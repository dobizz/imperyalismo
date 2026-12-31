package mcpserver

import (
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// An agent has the limits of its player's seat, and stricter ones of its own. This package has no numbers: whoever runs the matches
// counts, because the browser uses the same tokens. See "Limits" in docs/design/mcp-server.md.

// Budgets says whether agents may call now. What acts is counted by Orders, on the way that the commands of the browser take.
type Budgets interface {
	// AgentCall takes a token for a call of an agent of a player, by the name of the player at the login service. It returns how long
	// the player has to wait if there is none, or 0. Every call with a good token is counted.
	AgentCall(subject string) time.Duration
	// AgentRead does the same for something that the agents of a player read which is not about a match.
	AgentRead(user store.UserID) time.Duration
	// Read takes a token of a seat for something that an agent reads in a match, or returns a *Spent.
	Read(match store.MatchID, seat int) error
}

// Spent is the error for a call that did nothing, because a budget is used up.
type Spent struct {
	// Budget is "reads", "actions", "chat", "dry_runs" or "requests".
	Budget string
	// Wait is how long it takes until there is room again.
	Wait time.Duration
}

func (s *Spent) Error() string { return "the budget " + s.Budget + " is used up" }

const (
	// rateLimited is the result of a tool that acts and did not, because of a budget.
	rateLimited = "rate_limited"
	// The names of the numbers for programs in the metadata of an error, as the protocol wants names of others: with a prefix.
	metaLimit = "imperyalismo/limit"
	metaRetry = "imperyalismo/retry_after_seconds"
)

// spentAdvice says what each budget is. The time to wait comes after it.
var spentAdvice = map[string]string{
	"reads":    "Too many reads at once.",
	"actions":  "Too many orders at once, over all agents of the player. This one was not given.",
	"chat":     "Too many messages, and the player at the browser counts too. This one was not sent.",
	"dry_runs": "Too many dry runs at once. An order that has to wait for the player costs one too. Nothing has happened.",
	"requests": "The player has too many of your orders to confirm, or had today. This one was not given, and the player was not asked. There may be room sooner if the player answers.",
}

func (s *Spent) advice() string {
	n := seconds(s.Wait)
	unit := "seconds"
	if n == 1 {
		unit = "second"
	}
	return fmt.Sprintf("%s Try again in %d %s, and not before.", spentAdvice[s.Budget], n, unit)
}

// fields returns the part of an answer of a tool that acts which says that a budget is used up.
func (s *Spent) fields() map[string]any {
	return map[string]any{"result": rateLimited, "limit": s.Budget, "retry_after_seconds": seconds(s.Wait), "advice": s.advice()}
}

// spentSchema adds the fields of a Spent to those of an answer.
func spentSchema(properties map[string]any) map[string]any {
	properties["limit"] = choice("for "+rateLimited+": the budget that is used up", "actions", "chat", "dry_runs", "requests")
	properties["retry_after_seconds"] = whole("for " + rateLimited + ": how long to wait before the next try, which can use the same client_command_id")
	return properties
}

// answer returns the error of a tool for which nothing else can be said. An error has no data of its own, so the budget and the time
// to wait are in the metadata, for programs, and in the text, for the model.
func (s *Spent) answer() *mcp.CallToolResult {
	answer := &mcp.CallToolResult{Meta: mcp.Meta{metaLimit: s.Budget, metaRetry: seconds(s.Wait)}}
	answer.SetError(problem(s.advice()))
	return answer
}
