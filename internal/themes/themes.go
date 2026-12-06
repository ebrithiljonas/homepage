// Package themes finds theme stylesheets. A theme is a CSS file that only
// sets color variables. Built-in themes are embedded in the binary; extra
// ones can be dropped into a directory at runtime and take precedence.
package themes

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Registry looks up themes in an optional directory, then in the built-ins.
type Registry struct {
	dir     string
	builtin fs.FS
}

// New returns a Registry. dir may not exist (yet).
func New(dir string, builtin fs.FS) *Registry {
	return &Registry{dir: dir, builtin: builtin}
}

// ErrNotFound is returned for unknown or invalid theme names.
var ErrNotFound = errors.New("theme not found")

// CSS returns the stylesheet for name and a stamp that changes whenever the
// file does (zero for built-ins, which never change).
func (r *Registry) CSS(name string) (css string, stamp time.Time, err error) {
	if !validName.MatchString(name) {
		return "", time.Time{}, ErrNotFound
	}
	file := name + ".css"

	if r.dir != "" {
		p := filepath.Join(r.dir, file)
		if b, err := os.ReadFile(p); err == nil {
			fi, err := os.Stat(p)
			if err != nil {
				return "", time.Time{}, err
			}
			return string(b), fi.ModTime(), nil
		}
	}
	b, err := fs.ReadFile(r.builtin, file)
	if err != nil {
		return "", time.Time{}, ErrNotFound
	}
	return string(b), time.Time{}, nil
}

// Stamp returns the same stamp as CSS without reading the file contents.
// Unknown themes give the zero time.
func (r *Registry) Stamp(name string) time.Time {
	if r.dir == "" || !validName.MatchString(name) {
		return time.Time{}
	}
	if fi, err := os.Stat(filepath.Join(r.dir, name+".css")); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// List returns the names of all available themes, sorted.
func (r *Registry) List() []string {
	seen := map[string]bool{}
	add := func(fsys fs.FS) {
		entries, err := fs.ReadDir(fsys, ".")
		if err != nil {
			return
		}
		for _, e := range entries {
			name, ok := strings.CutSuffix(e.Name(), ".css")
			if ok && !e.IsDir() && validName.MatchString(name) {
				seen[name] = true
			}
		}
	}
	add(r.builtin)
	if r.dir != "" {
		add(os.DirFS(r.dir))
	}

	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
