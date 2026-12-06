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

	"github.com/ebrithiljonas/homepage/internal/icons"
	"github.com/ebrithiljonas/homepage/internal/page"
	"github.com/ebrithiljonas/homepage/internal/store"
	"github.com/ebrithiljonas/homepage/internal/themes"
	"github.com/ebrithiljonas/homepage/web"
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
	r, err := page.New(web.Template(), web.Style(), web.EditStyle(), idx.Has)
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

func put(t *testing.T, url, contentType, payload string, header ...string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("PUT", url, strings.NewReader(payload))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func currentJSON(t *testing.T, ts *httptest.Server) (store.Data, []string) {
	t.Helper()
	var got struct {
		Data   store.Data
		Themes []string
	}
	if err := json.Unmarshal([]byte(body(t, get(t, ts.URL+"/api/data"))), &got); err != nil {
		t.Fatal(err)
	}
	return got.Data, got.Themes
}

func TestSaveRoundTrip(t *testing.T) {
	ts, _ := newTestServer(t)

	d, themeNames := currentJSON(t, ts)
	if len(themeNames) == 0 || d.Version != 1 {
		t.Fatalf("unexpected GET /api/data: %+v %v", d, themeNames)
	}
	d.Title = "Saved via API"
	d.Groups[0].Links = append(d.Groups[0].Links, store.Link{Name: "New", URL: "https://new.example.com"})
	payload, _ := json.Marshal(d)

	resp := put(t, ts.URL+"/api/data", "application/json", string(payload))
	if resp.StatusCode != 200 {
		t.Fatalf("PUT status = %d: %s", resp.StatusCode, body(t, resp))
	}

	html := body(t, get(t, ts.URL+"/"))
	if !strings.Contains(html, "Saved via API") || !strings.Contains(html, "https://new.example.com") {
		t.Error("saved change is not visible on the page")
	}
	if got, _ := currentJSON(t, ts); got.Version != 2 {
		t.Errorf("version = %d, want 2", got.Version)
	}

	// The same (now stale) document again is a conflict.
	if r := put(t, ts.URL+"/api/data", "application/json", string(payload)); r.StatusCode != http.StatusConflict {
		t.Errorf("stale PUT = %d, want 409", r.StatusCode)
	}
}

func TestSaveRejectsBadInput(t *testing.T) {
	ts, _ := newTestServer(t)
	d, _ := currentJSON(t, ts)
	d.Groups[0].Links[0].URL = "javascript:alert(1)"
	badURL, _ := json.Marshal(d)

	tests := []struct {
		name        string
		contentType string
		payload     string
		header      []string
		want        int
	}{
		{"invalid url", "application/json", string(badURL), nil, 400},
		{"not json", "application/json", "{nope", nil, 400},
		{"unknown field", "application/json", `{"version":1,"title":"x","theme":"t","groups":[],"evil":1}`, nil, 400},
		{"wrong content type", "text/plain", string(badURL), nil, 415},
		{"no content type", "", `{}`, nil, 415},
		{"cross-site fetch", "application/json", `{}`, []string{"Sec-Fetch-Site", "cross-site"}, 403},
		{"foreign origin", "application/json", `{}`, []string{"Origin", "https://evil.example"}, 403},
		{"too large", "application/json", `{"title":"` + strings.Repeat("a", 2<<20) + `"}`, nil, 413},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := put(t, ts.URL+"/api/data", tt.contentType, tt.payload, tt.header...)
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d: %s", resp.StatusCode, tt.want, body(t, resp))
			}
		})
	}

	// Nothing above may have changed the data.
	if got, _ := currentJSON(t, ts); got.Version != 1 {
		t.Errorf("rejected requests changed the data (version %d)", got.Version)
	}

	// Same-origin browser requests pass.
	d, _ = currentJSON(t, ts)
	ok, _ := json.Marshal(d)
	if r := put(t, ts.URL+"/api/data", "application/json", string(ok), "Sec-Fetch-Site", "same-origin"); r.StatusCode != 200 {
		t.Errorf("same-origin PUT = %d", r.StatusCode)
	}
}

func TestEditPage(t *testing.T) {
	ts, _ := newTestServer(t)

	view := get(t, ts.URL+"/")
	if csp := view.Header.Get("Content-Security-Policy"); strings.Contains(csp, "script-src") {
		t.Errorf("view page must not allow scripts: %s", csp)
	}

	edit := get(t, ts.URL+"/?edit")
	if csp := edit.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("edit page must allow its own script: %s", csp)
	}
	if !strings.Contains(body(t, edit), `<script src="/edit.js"`) {
		t.Error("edit page does not load the editor")
	}

	js := get(t, ts.URL+"/edit.js")
	if js.StatusCode != 200 || !strings.HasPrefix(js.Header.Get("Content-Type"), "text/javascript") {
		t.Errorf("/edit.js = %d %s", js.StatusCode, js.Header.Get("Content-Type"))
	}

	css := get(t, ts.URL+"/themes/tokyo-night.css")
	if css.StatusCode != 200 || !strings.Contains(body(t, css), "--accent") {
		t.Errorf("theme css = %d", css.StatusCode)
	}
	for _, p := range []string{"/themes/nope.css", "/themes/tokyo-night", "/themes/..%2Fx.css"} {
		if r := get(t, ts.URL+p); r.StatusCode != 404 {
			t.Errorf("GET %s = %d, want 404", p, r.StatusCode)
		}
	}
}
