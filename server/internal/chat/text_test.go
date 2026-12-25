package chat

import (
	"errors"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ text, want string }{
		"plain":                 {"Hello, Venice!", "Hello, Venice!"},
		"markup stays text":     {"<script>alert(1)</script>", "<script>alert(1)</script>"},
		"other scripts":         {"Привет, 明 مرحبا 🏰", "Привет, 明 مرحبا 🏰"},
		"trimmed":               {" \u3000 hi \t\n", "hi"},
		"line breaks":           {"a\r\nb\nc\rd\u2028e\u2029f\u0085g\th", "a b c d e f g h"},
		"controls":              {"a\x00b\x1b[31mc\x7f", "ab[31mc"},
		"direction":             {"a\u202eb\u2066c\u200fd\u061ce", "abcde"},
		"zero width":            {"a\u200bb\u200dc\ufeffd\u00ade\u2060f", "abcdef"},
		"fillers":               {"a\u3164b\u115fc\u2800d\u034fe", "abcde"},
		"tags and selectors":    {"a\U000e0041b\ufe0fc\U000e0100", "abc"},
		"private use":           {"a\ue000b", "ab"},
		"as long as it may be":  {strings.Repeat("明", MaxLength), strings.Repeat("明", MaxLength)},
		"hidden do not count":   {strings.Repeat("a\u200b", MaxLength), strings.Repeat("a", MaxLength)},
		"spaces do not count":   {"  " + strings.Repeat("a", MaxLength) + "  ", strings.Repeat("a", MaxLength)},
		"empty":                 {"", ""},
		"only spaces":           {" \n\u00a0", ""},
		"only hidden":           {"\u200b\u202e\u3164", ""},
		"a space between those": {"\u200b \u200b", ""},
		"too long":              {strings.Repeat("a", MaxLength+1), ""},
		"not UTF-8":             {"a\xff", ""},
	} {
		got, err := Clean(c.text)
		if got != c.want || errors.Is(err, ErrText) != (c.want == "") {
			t.Errorf("%s: %q, %v; want %q", name, got, err, c.want)
		}
	}
}
