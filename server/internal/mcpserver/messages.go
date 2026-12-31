package mcpserver

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// Talk is the chat of a match as one player may read it.
type Talk struct {
	// Nation is the key of the player's own nation.
	Nation string
	// History is the message that a new socket of the player would get.
	History *pb.ChatHistory
	// Writers has who wrote each message of the history.
	Writers []Writer
}

// Writer is who wrote a message. The nation does not say it: a player can leave, and another one take over the nation.
type Writer struct {
	// Own says that it was the player whom the agent plays for.
	Own bool
	// Name is the display name of the writer, or empty if there is none or the writer does not play the nation any more.
	Name string
}

// Chats has the messages of the matches that run here. It returns ErrNotRunning and ErrNoSeat.
type Chats interface {
	// Talk returns what the browser of the player gets of the chat with a new connection, and nothing else.
	Talk(ctx context.Context, at Seat) (Talk, error)
}

// line is a message as an agent reads it. From and To are keys of nations.
type line struct {
	From   string     `json:"from"`
	To     string     `json:"to"`
	SentAt string     `json:"sent_at"`
	Name   *untrusted `json:"untrusted_sender_name,omitempty"`
	Body   *untrusted `json:"untrusted_body"`
}

type messagesCall struct {
	inMatch
	paging
}

// addMessagesTool adds the only tool that returns what other players write in a match, and the only one with their names. It does
// not say whom the player has muted, nor that messages are missing.
func addMessagesTool(s *Server) {
	addMatchTool(s, ScopeChat, &mcp.Tool{
		Name: "get_messages",
		Description: "Shows the last messages that the player can read in a match, the newest first: those to everyone, and those between the player and one other. " +
			"Call it with a small limit to see only what is new. " + untrustedHelp + " " + pagesOnly,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(true)},
		InputSchema: arguments(pagingArguments(map[string]any{matchArgument: text("the ID of the match")}), matchArgument),
		OutputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"messages", "nation"}, "$defs": untrustedSchema(), "properties": map[string]any{
			"nation": text("the key of your nation"),
			"messages": map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"from", "to", "sent_at", "untrusted_body"}, "properties": map[string]any{
					"from":                  text("the key of the nation that wrote it. Another player may have had it then, also your own: see written_by"),
					"to":                    text("the key of the nation that it is for, or " + everyone),
					"sent_at":               text("when it was sent"),
					"untrusted_sender_name": marked("the name of the player who wrote it; not there if that player has left the nation or has chosen none"),
					"untrusted_body":        marked("the message"),
				},
			}},
			"next_cursor": text("for the next page, if there is one"),
		}},
	}, func(ctx context.Context, at seat, in messagesCall) (map[string]any, error) {
		talk, err := s.cfg.Chats.Talk(ctx, Seat{at.match, at.user, at.no})
		if err != nil {
			return nil, viewProblem(err)
		}
		out := map[string]any{"nation": talk.Nation, "messages": []any{}}
		b := book{tool: "get_messages", match: string(at.match), user: string(at.user), seat: at.no}
		return out, s.page(ctx, b, in.paging, lines(talk), out)
	})
}

// lines returns the messages as entries of a list with the newest first.
func lines(talk Talk) []entry {
	messages := talk.History.GetMessages()
	entries := make([]entry, len(messages))
	second, same := int64(-1), 0
	for i, m := range messages {
		// The number counts only messages of the same second that the player can read. So a cursor does not tell of others, as
		// the ID in the database would.
		if same++; m.GetSentAt() != second {
			second, same = m.GetSentAt(), 0
		}
		entries[i] = entry{list: "messages", key: fmt.Sprintf("%020d%s%05d", math.MaxInt64-second, separator, historyMost-same), value: func() any {
			by, to := byOther, m.GetRecipient()
			if talk.Writers[i].Own {
				by = byPlayer
			}
			if to == "" {
				to = everyone
			}
			return line{
				From: m.GetSender(), To: to, SentAt: time.Unix(m.GetSentAt(), 0).UTC().Format(time.RFC3339),
				Name: mark(talk.Writers[i].Name, by, mostName), Body: mark(m.GetBody(), by, mostBody),
			}
		}}
	}
	return entries
}

// historyMost is more than the messages of a history.
const historyMost = 99999
