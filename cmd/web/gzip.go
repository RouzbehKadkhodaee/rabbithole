package main

import (
	"compress/gzip"
	"net/http"
	"strings"
	"sync"
)

var gzipPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
		return w
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	compress    bool
}

func (g *gzipResponseWriter) WriteHeader(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true

	h := g.Header()
	ct := h.Get("Content-Type")

	g.compress = h.Get("Content-Encoding") == "" &&
		status != http.StatusNoContent && status != http.StatusNotModified && status != http.StatusPartialContent &&
		(strings.HasPrefix(ct, "text/") || strings.HasPrefix(ct, "application/json") ||
			strings.HasPrefix(ct, "application/javascript") || strings.HasPrefix(ct, "image/svg"))

	if g.compress {
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		g.gz.Reset(g.ResponseWriter)
	}

	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}

	if g.compress {
		return g.gz.Write(b)
	}

	return g.ResponseWriter.Write(b)
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// compressResponses gzips text responses (HTML, CSS, JS, JSON) for
// clients that ask for it. Images and video are already compressed and
// pass through untouched.
func compressResponses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Add("Vary", "Accept-Encoding")

		gz := gzipPool.Get().(*gzip.Writer)
		grw := &gzipResponseWriter{ResponseWriter: w, gz: gz}

		defer func() {
			if grw.compress {
				gz.Close()
			}
			gz.Reset(nil)
			gzipPool.Put(gz)
		}()

		next.ServeHTTP(grw, r)
	})
}
