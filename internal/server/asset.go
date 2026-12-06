package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

// asset is a response body that is compressed once and then served many
// times, with ETag / conditional request handling.
type asset struct {
	contentType  string
	cacheControl string
	modTime      time.Time // zero = no Last-Modified
	raw          []byte
	gz           []byte // nil if compression does not help
	etag         string
}

func newAsset(contentType, cacheControl string, modTime time.Time, raw []byte) *asset {
	sum := sha256.Sum256(raw)
	a := &asset{
		contentType:  contentType,
		cacheControl: cacheControl,
		modTime:      modTime,
		raw:          raw,
		etag:         `"` + hex.EncodeToString(sum[:8]) + `"`,
	}

	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(raw)
	zw.Close()
	if buf.Len() < len(raw) {
		a.gz = buf.Bytes()
	}
	return a
}

func (a *asset) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", a.contentType)
	h.Set("Cache-Control", a.cacheControl)
	h.Add("Vary", "Accept-Encoding")

	body, etag := a.raw, a.etag
	if a.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		body = a.gz
		etag = strings.TrimSuffix(etag, `"`) + `-gz"`
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("ETag", etag)

	// ServeContent answers If-None-Match / If-Modified-Since and HEAD for us.
	http.ServeContent(w, r, "", a.modTime, bytes.NewReader(body))
}
