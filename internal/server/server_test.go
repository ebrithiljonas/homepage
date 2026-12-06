package server

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonas/homepage/internal/icons"
	"github.com/jonas/homepage/internal/page"
	"github.com/jonas/homepage/internal/store"
	"github.com/jonas/homepage/internal/themes"
	"github.com/jonas/homepage/web"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	iconsDir := filepath.Join(dir, "icons")
	if err := os.MkdirAll(iconsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg">` + strings.Repeat("<g/>", 100) + `</svg>`
	if err := os.WriteFile(filepath.Join(iconsDir, "jellyfin.svg"), []byte(svg), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(dir, "data", "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	idx := icons.Load(iconsDir)
	r, err := page.New(web.Template(), web.Style(), idx.Has)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(st, themes.New(filepath.Join(dir, "data", "themes"), web.Themes()), idx, r)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st
}

func get(t *testing.T, url string, header ...string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	// Do not let the transport add or strip gzip on its own.
	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func body(t *testing.T, resp *http.Response) string {
	t.Helper()
	var r io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		r = zr
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestIndexPage(t *testing.T) {
	ts, _ := newTestServer(t)

	resp := get(t, ts.URL+"/", "Accept-Encoding", "gzip")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("status %d, encoding %q", resp.StatusCode, resp.Header.Get("Content-Encoding"))
	}
	html := body(t, resp)
	for _, want := range []string{"Jellyfin", `src="/icons/jellyfin.svg"`, "--accent: #7aa2f7"} {
		if !strings.Contains(html, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	if resp.Header.Get("Content-Security-Policy") == "" {
		t.Error("missing CSP header")
	}

	// Conditional request with the ETag gives 304.
	if again := get(t, ts.URL+"/", "Accept-Encoding", "gzip", "If-None-Match", resp.Header.Get("ETag")); again.StatusCode != 304 {
		t.Errorf("conditional status = %d, want 304", again.StatusCode)
	}

	// Without gzip support the plain body is served.
	if plain := get(t, ts.URL+"/"); plain.Header.Get("Content-Encoding") != "" {
		t.Error("plain client got gzip")
	}
}

func TestPageUpdatesWhenDataChanges(t *testing.T) {
	ts, st := newTestServer(t)

	d, _ := st.Snapshot()
	d.Title = "Renamed Lab"
	if _, err := st.Save(d); err != nil {
		t.Fatal(err)
	}
	if html := body(t, get(t, ts.URL+"/")); !strings.Contains(html, "Renamed Lab") {
		t.Error("page does not show the saved title")
	}
}

func TestUnknownThemeFallsBack(t *testing.T) {
	ts, st := newTestServer(t)
	d, _ := st.Snapshot()
	d.Theme = "does-not-exist"
	if _, err := st.Save(d); err != nil {
		t.Fatal(err)
	}
	resp := get(t, ts.URL+"/")
	if resp.StatusCode != 200 || !strings.Contains(body(t, resp), "--accent") {
		t.Errorf("fallback theme not applied (status %d)", resp.StatusCode)
	}
}

func TestIcons(t *testing.T) {
	ts, _ := newTestServer(t)

	resp := get(t, ts.URL+"/icons/jellyfin.svg", "Accept-Encoding", "gzip")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/svg+xml" ||
		resp.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(resp.Header.Get("Cache-Control"), "max-age") {
		t.Errorf("unexpected icon response: %d %v", resp.StatusCode, resp.Header)
	}

	for _, p := range []string{"/icons/missing.svg", "/icons/jellyfin", "/icons/..%2Fdata.json", "/icons/%2e%2e%2fdata.json.svg"} {
		if r := get(t, ts.URL+p); r.StatusCode != 404 {
			t.Errorf("GET %s = %d, want 404", p, r.StatusCode)
		}
	}

	var list struct{ Icons []string }
	if err := json.Unmarshal([]byte(body(t, get(t, ts.URL+"/api/icons"))), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Icons) != 1 || list.Icons[0] != "jellyfin" {
		t.Errorf("icon list = %v", list.Icons)
	}
}

func TestNotFoundAndHealth(t *testing.T) {
	ts, _ := newTestServer(t)
	if r := get(t, ts.URL+"/nope"); r.StatusCode != 404 {
		t.Errorf("/nope = %d", r.StatusCode)
	}
	if r := get(t, ts.URL+"/healthz"); r.StatusCode != 200 {
		t.Errorf("/healthz = %d", r.StatusCode)
	}
}
