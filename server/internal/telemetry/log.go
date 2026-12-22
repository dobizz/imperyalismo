// Package telemetry provides structured logs, request IDs and metrics.
package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"slices"
	"strings"
)

const redacted = "[REDACTED]"

// NewLogger returns a logger that writes one JSON object per line. It adds the
// request ID from the context, and hides the value of every attribute whose key,
// or the key of any group around it, names a secret. See isSensitive.
//
// Redaction works on keys only. Never put a secret in a message or an error text.
func NewLogger(w io.Writer) *slog.Logger {
	return slog.New(contextHandler{slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: redactAttr})})
}

// contextHandler adds the request ID to records logged with a request's context.
type contextHandler struct{ slog.Handler }

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := RequestID(ctx); id != "" {
		r = r.Clone()
		r.AddAttrs(slog.String("request_id", id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}

func redactAttr(groups []string, a slog.Attr) slog.Attr {
	if isSensitive(a.Key) || slices.ContainsFunc(groups, isSensitive) {
		return slog.String(a.Key, redacted)
	}
	if a.Value.Kind() == slog.KindAny {
		a.Value = redactAny(a.Value)
	}
	return a
}

// redactAny hides secrets inside maps and structs, such as an http.Header,
// using the names they have in JSON.
func redactAny(v slog.Value) slog.Value {
	value := v.Any()
	_, isMarshaler := value.(json.Marshaler)
	if _, isError := value.(error); isError && !isMarshaler {
		return v // slog writes the error text.
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return v // slog reports the same encoding error instead of the value.
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber() // Keep large integers exact.
	var decoded any
	if err := decoder.Decode(&decoded); err != nil || !redactJSON(decoded) {
		return v
	}
	return slog.AnyValue(decoded)
}

// redactJSON hides secrets in place and reports whether it found any.
func redactJSON(v any) bool {
	found := false
	switch v := v.(type) {
	case map[string]any:
		for key, value := range v {
			if isSensitive(key) {
				v[key] = redacted
				found = true
			} else if redactJSON(value) {
				found = true
			}
		}
	case []any:
		for _, value := range v {
			if redactJSON(value) {
				found = true
			}
		}
	}
	return found
}

var (
	// A key is sensitive if it contains one of these, so "accessToken",
	// "Set-Cookie" and "db_password" are all covered.
	sensitiveParts = []string{
		"token", "cookie", "authorization", "password", "passwd", "secret",
		"credential", "apikey", "privatekey", "databaseurl",
	}
	// Short or common words are sensitive only as the whole key.
	sensitiveKeys = []string{"dsn", "jwt", "session", "sessionid", "ticket"}

	keySeparators = strings.NewReplacer("_", "", "-", "", ".", "", " ", "")
)

func isSensitive(key string) bool {
	key = keySeparators.Replace(strings.ToLower(key))
	return slices.Contains(sensitiveKeys, key) ||
		slices.ContainsFunc(sensitiveParts, func(part string) bool { return strings.Contains(key, part) })
}
