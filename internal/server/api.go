package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/ebrithiljonas/homepage/internal/store"
	"github.com/ebrithiljonas/homepage/internal/themes"
)

const maxBodyBytes = 1 << 20 // 1 MiB is far more than any link list needs

// handleGetData returns the document for the editor, plus the theme names.
func (s *Server) handleGetData(w http.ResponseWriter, _ *http.Request) {
	d, _ := s.store.Snapshot()
	writeJSON(w, http.StatusOK, struct {
		Data   store.Data `json:"data"`
		Themes []string   `json:"themes"`
	}{d, s.themes.List()})
}

// handlePutData validates and stores a new document.
func (s *Server) handlePutData(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-site request refused")
		return
	}
	// A cross-origin page cannot send this content type without a CORS
	// preflight, which this server never approves.
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var d store.Data
	if err := dec.Decode(&d); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	saved, err := s.store.Save(d)
	switch {
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil && isValidation(err):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		slog.Error("save data", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save")
	default:
		writeJSON(w, http.StatusOK, saved)
	}
}

// handleTheme serves a theme stylesheet, used by the editor for live preview.
func (s *Server) handleTheme(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutSuffix(r.PathValue("file"), ".css")
	if !ok {
		http.NotFound(w, r)
		return
	}
	css, _, err := s.themes.CSS(name)
	if errors.Is(err, themes.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(css))
}

// isValidation tells a bad document (the client's fault, 400) apart from a
// failure to write it (ours, 500).
func isValidation(err error) bool {
	var v *store.ValidationError
	return errors.As(err, &v)
}

// sameOrigin refuses state-changing requests that a browser marks as coming
// from another site. Requests without these headers (curl, scripts) pass.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		return err == nil && u.Host == r.Host
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
