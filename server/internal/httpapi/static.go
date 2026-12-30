package httpapi

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// static is a JSON answer that stays the same as long as the server runs. A browser keeps it and asks each time whether
// it still holds, so it is sent once and never out of date.
type static struct {
	plain, zipped []byte
	tag           string
}

func newStatic(value any) static {
	plain, _ := json.Marshal(value) // Strings and numbers never fail.
	var zipped bytes.Buffer
	w, _ := gzip.NewWriterLevel(&zipped, gzip.BestCompression)
	_, _ = w.Write(plain) // Nor does writing to memory.
	_ = w.Close()
	sum := sha256.Sum256(plain)
	return static{plain, zipped.Bytes(), hex.EncodeToString(sum[:16])}
}

func (s static) serve(w http.ResponseWriter, r *http.Request, _ store.User) {
	body, tag := s.plain, `"`+s.tag+`"`
	h := w.Header()
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		body, tag = s.zipped, `"`+s.tag+`-gzip"`
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", tag)
	h.Set("Vary", "Accept-Encoding")
	h.Set("Content-Type", "application/json")
	if strings.Contains(r.Header.Get("If-None-Match"), tag) {
		h.Del("Content-Encoding")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(body)
}
