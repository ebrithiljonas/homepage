// Package server wires the store, themes and icons into an http.Handler.
package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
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

	editJS *asset

	iconsMu  sync.Mutex
	iconAsst map[string]iconAsset // icons already requested, compressed once
	listGen  uint64               // icon generation the cached list was built for
	list     *asset               // GET /api/icons

	pageMu sync.Mutex
	cached *pageCache
}

// pageCache holds both variants of the rendered page together with what they
// were rendered from.
type pageCache struct {
	gen   uint64
	icons uint64 // icon generation: a new or removed icon changes the page
	theme string
	stamp time.Time
	view  *asset // what visitors get
	edit  *asset // the same page with the editor (/?edit)
}

// New creates a Server.
func New(s *store.Store, t *themes.Registry, i *icons.Index, r *page.Renderer) (*Server, error) {
	return &Server{
		store:    s,
		themes:   t,
		icons:    i,
		render:   r,
		editJS:   newAsset("text/javascript; charset=utf-8", pageCacheControl, time.Time{}, web.EditScript()),
		iconAsst: map[string]iconAsset{},
	}, nil
}

// Handler returns the routes of the site.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /icons/{file}", s.handleIcon)
	mux.HandleFunc("GET /api/icons", s.handleIconList)
	mux.HandleFunc("PUT /api/icons/{name}", s.handlePutIcon)
	mux.HandleFunc("DELETE /api/icons/{name}", s.handleDeleteIcon)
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

// currentPage returns the rendered page, re-rendering only if the data, the
// icons or the theme file changed since the last request.
func (s *Server) currentPage() (*pageCache, error) {
	d, gen := s.store.Snapshot()
	s.icons.Refresh()
	igen := s.icons.Generation()
	stamp := s.themes.Stamp(d.Theme)

	s.pageMu.Lock()
	defer s.pageMu.Unlock()

	if c := s.cached; c != nil && c.gen == gen && c.icons == igen && c.theme == d.Theme && c.stamp.Equal(stamp) {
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
	c := &pageCache{gen: gen, icons: igen, theme: d.Theme, stamp: stamp}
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

// iconAsset is a served icon and the file state it was built from, so a
// replaced icon is noticed.
type iconAsset struct {
	entry icons.Entry
	asset *asset
}

var iconTypes = map[string]string{
	"svg":  "image/svg+xml",
	"png":  "image/png",
	"webp": "image/webp",
	"jpg":  "image/jpeg",
}

// Uploaded SVGs are only ever shown through <img>, where scripts do not run.
// This policy also stops them if someone opens an icon URL directly.
const iconCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	dot := strings.LastIndexByte(file, '.')
	if dot < 0 {
		http.NotFound(w, r)
		return
	}
	name, ext := file[:dot], file[dot+1:]

	s.icons.Refresh()
	e, ok := s.icons.Lookup(name)
	if !ok || e.Ext != ext {
		http.NotFound(w, r)
		return
	}

	s.iconsMu.Lock()
	cached, found := s.iconAsst[name]
	if !found || cached.entry != e {
		raw, err := os.ReadFile(e.Path)
		if err != nil {
			s.iconsMu.Unlock()
			http.NotFound(w, r)
			return
		}
		cached = iconAsset{entry: e, asset: newAsset(iconTypes[ext], iconCacheControl, e.Mod, raw)}
		s.iconAsst[name] = cached
	}
	s.iconsMu.Unlock()

	w.Header().Set("Content-Security-Policy", iconCSP)
	cached.asset.serve(w, r)
}

// handleIconList returns what the editor's icon picker needs: the names of
// the bundled icons (always SVG) and the uploaded ones with their URLs.
func (s *Server) handleIconList(w http.ResponseWriter, r *http.Request) {
	s.icons.Refresh()
	gen := s.icons.Generation()

	s.iconsMu.Lock()
	if s.list == nil || s.listGen != gen {
		type custom struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		}
		list := struct {
			Icons  []string `json:"icons"`
			Custom []custom `json:"custom"`
		}{Icons: nonNil(s.icons.Bundled()), Custom: []custom{}}
		for _, e := range s.icons.Custom() {
			list.Custom = append(list.Custom, custom{e.Name, e.URL()})
		}
		raw, err := json.Marshal(list)
		if err != nil {
			s.iconsMu.Unlock()
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		// Revalidate every time: the list changes when icons are uploaded.
		s.list, s.listGen = newAsset("application/json", "no-cache", time.Time{}, raw), gen
	}
	a := s.list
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
