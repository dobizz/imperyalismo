// Package chat says what the text of a message between players may be. The gateway carries the messages and the store
// keeps them. See "Chat" in docs/design/architecture.md.
package chat

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLength is the most characters that a message has. The database checks the same.
const MaxLength = 500

// ErrText reports a message of which nothing is left, or that is too long.
var ErrText = errors.New("invalid chat text")

// Clean returns the text of a message as it is saved and shown. Line breaks and tabs become spaces. Characters that
// nobody sees, that control something or that change the direction of writing are removed, because they could hide a
// part of a text or make it look like another. Then the ends are trimmed, and what is left must have 1 to
// [MaxLength] characters.
func Clean(text string) (string, error) { return CleanUpTo(text, MaxLength) }

// CleanUpTo is Clean for another text of a player with its own limit, such as a report.
func CleanUpTo(text string, longest int) (string, error) {
	if !utf8.ValidString(text) {
		return "", ErrText
	}
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == '\u0085' || r == '\u2028' || r == '\u2029':
			return ' '
		case hidden(r):
			return -1
		}
		return r
	}, strings.ReplaceAll(text, "\r\n", "\n")))
	if n := utf8.RuneCountInString(text); n < 1 || n > longest {
		return "", ErrText
	}
	return text, nil
}

// hidden reports whether a character is a control, or invisible or changes the direction of writing.
func hidden(r rune) bool {
	const brailleBlank = '\u2800'
	return r == brailleBlank || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Variation_Selector,
		unicode.Other_Default_Ignorable_Code_Point)
}
