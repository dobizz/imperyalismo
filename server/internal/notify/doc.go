// Package notify tells players who are away what happened to them, by email if they have asked for that. See "Alerts" in
// docs/design/gameplay.md and docs/design/architecture.md.
//
// It looks at the matches from outside, and never holds a queue: what waits for an email is in the journals of the matches. All
// that it learns of a match are numbers by kind, from match.News.
package notify
