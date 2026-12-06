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

	"github.com/jonas/homepage/internal/icons"
	"github.com/jonas/homepage/internal/page"
	"github.com/jonas/homepage/internal/store"
	"github.com/jonas/homepage/internal/themes"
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
	iconsMu  sync.Mutex
	iconAsst map[string]*asset // icons already requested, compressed once

	pageMu sync.Mutex
	cached *pageCache
}

// pageCache is the rendered page together with what it was rendered from.
type pageCache struct {
	gen   uint64
	theme string
	stamp time.Time
	asset *asset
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
		iconAsst: map[string]*asset{},
	}, nil
}

// Handler returns the routes of the site.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /icons/{file}", s.handleIcon)
	mux.HandleFunc("GET /api/icons", func(w http.ResponseWriter, r *http.Request) { s.iconList.serve(w, r) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	return secureHeaders(mux)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	a, err := s.currentPage()
	if err != nil {
		slog.Error("render page", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	a.serve(w, r)
}

// currentPage returns the rendered page, re-rendering only if the data or the
// theme file changed since the last request.
func (s *Server) currentPage() (*asset, error) {
	d, gen := s.store.Snapshot()
	stamp := s.themes.Stamp(d.Theme)

	s.pageMu.Lock()
	defer s.pageMu.Unlock()

	if c := s.cached; c != nil && c.gen == gen && c.theme == d.Theme && c.stamp.Equal(stamp) {
		return c.asset, nil
	}

	css, _, err := s.themes.CSS(d.Theme)
	if errors.Is(err, themes.ErrNotFound) {
		slog.Warn("unknown theme, using default", "theme", d.Theme, "default", store.DefaultTheme)
		css, _, err = s.themes.CSS(store.DefaultTheme)
	}
	if err != nil {
		return nil, err
	}
	html, err := s.render.Render(d, css)
	if err != nil {
		return nil, err
	}
	a := newAsset("text/html; charset=utf-8", pageCacheControl, time.Time{}, html)
	s.cached = &pageCache{gen: gen, theme: d.Theme, stamp: stamp, asset: a}
	return a, nil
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

// secureHeaders adds conservative defaults. The page has no scripts, so the
// policy is strict; it will be relaxed for the editor script later.
func secureHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' http: https: data:; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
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
