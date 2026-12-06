// Package server wires the store, themes and icons into an http.Handler.
package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ebrithiljonas/homepage/internal/icons"
	"github.com/ebrithiljonas/homepage/internal/page"
	"github.com/ebrithiljonas/homepage/internal/store"
	"github.com/ebrithiljonas/homepage/internal/themes"
	"github.com/ebrithiljonas/homepage/web"
)

const (
	// The page is revalidated on every load (cheap 304s via ETag) so edits
	// show up immediately; icons never change, so they are cached for a week.
	pageCacheControl = "no-cache"
	iconCacheControl = "public, max-age=604800"
)

// Server serves the page, the icons and the icon index.
type Server struct {
	store  *store.Store
	themes *themes.Registry
	icons  *icons.Index
	render *page.Renderer

	iconList *asset
	editJS   *asset
	iconsMu  sync.Mutex
	iconAsst map[string]*asset // icons already requested, compressed once

	pageMu sync.Mutex
	cached *pageCache
}

// pageCache holds both variants of the rendered page together with what they
// were rendered from.
type pageCache struct {
	gen   uint64
	theme string
	stamp time.Time
	view  *asset // what visitors get
	edit  *asset // the same page with the editor (/?edit)
}

// New creates a Server.
func New(s *store.Store, t *themes.Registry, i *icons.Index, r *page.Renderer) (*Server, error) {
	list, err := json.Marshal(struct {
		Icons []string `json:"icons"`
	}{Icons: nonNil(i.Names())})
	if err != nil {
		return nil, err
	}
	return &Server{
		store:    s,
		themes:   t,
		icons:    i,
		render:   r,
		iconList: newAsset("application/json", "public, max-age=3600", time.Time{}, list),
		editJS:   newAsset("text/javascript; charset=utf-8", pageCacheControl, time.Time{}, web.EditScript()),
		iconAsst: map[string]*asset{},
	}, nil
}

// Handler returns the routes of the site.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /icons/{file}", s.handleIcon)
	mux.HandleFunc("GET /api/icons", func(w http.ResponseWriter, r *http.Request) { s.iconList.serve(w, r) })
	mux.HandleFunc("GET /api/data", s.handleGetData)
	mux.HandleFunc("PUT /api/data", s.handlePutData)
	mux.HandleFunc("GET /themes/{file}", s.handleTheme)
	mux.HandleFunc("GET /edit.js", func(w http.ResponseWriter, r *http.Request) { s.editJS.serve(w, r) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	return secureHeaders(mux)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	c, err := s.currentPage()
	if err != nil {
		slog.Error("render page", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if r.URL.Query().Has("edit") {
		w.Header().Set("Content-Security-Policy", editCSP)
		c.edit.serve(w, r)
		return
	}
	c.view.serve(w, r)
}

// currentPage returns the rendered page, re-rendering only if the data or the
// theme file changed since the last request.
func (s *Server) currentPage() (*pageCache, error) {
	d, gen := s.store.Snapshot()
	stamp := s.themes.Stamp(d.Theme)

	s.pageMu.Lock()
	defer s.pageMu.Unlock()

	if c := s.cached; c != nil && c.gen == gen && c.theme == d.Theme && c.stamp.Equal(stamp) {
		return c, nil
	}

	css, _, err := s.themes.CSS(d.Theme)
	if errors.Is(err, themes.ErrNotFound) {
		slog.Warn("unknown theme, using default", "theme", d.Theme, "default", store.DefaultTheme)
		css, _, err = s.themes.CSS(store.DefaultTheme)
	}
	if err != nil {
		return nil, err
	}
	c := &pageCache{gen: gen, theme: d.Theme, stamp: stamp}
	for _, v := range []struct {
		edit bool
		dst  **asset
	}{{false, &c.view}, {true, &c.edit}} {
		html, err := s.render.Render(d, css, v.edit)
		if err != nil {
			return nil, err
		}
		*v.dst = newAsset("text/html; charset=utf-8", pageCacheControl, time.Time{}, html)
	}
	s.cached = c
	return c, nil
}

func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutSuffix(r.PathValue("file"), ".svg")
	if !ok {
		http.NotFound(w, r)
		return
	}

	s.iconsMu.Lock()
	a := s.iconAsst[name]
	if a == nil {
		raw, mod, found := s.icons.Read(name)
		if !found {
			s.iconsMu.Unlock()
			http.NotFound(w, r)
			return
		}
		a = newAsset("image/svg+xml", iconCacheControl, mod, raw)
		s.iconAsst[name] = a
	}
	s.iconsMu.Unlock()

	a.serve(w, r)
}

// The page itself has no scripts, so its policy is strict. Only the editing
// variant may run the editor script (same origin) and talk to the API.
const (
	viewCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' http: https: data:; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	editCSP = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' http: https: data:; connect-src 'self'; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// secureHeaders adds conservative defaults to every response.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", viewCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
