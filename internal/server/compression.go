package server

import (
	"compress/gzip"
	"net/http"
	"strings"
)

type compressed struct {
	http.ResponseWriter
	stream *gzip.Writer
}

func (c compressed) Write(b []byte) (int, error) { return c.stream.Write(b) }
func compress(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		for _, encoding := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
			if strings.TrimSpace(encoding) == "gzip" {
				w.Header().Set("Content-Encoding", "gzip")
				stream := gzip.NewWriter(w)
				defer func() { _ = stream.Close() }()
				next(compressed{w, stream}, r)
				return
			}
		}
		next(w, r)
	}
}
