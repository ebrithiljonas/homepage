// Package icons indexes the bundled icon collection (a directory of
// <name>.svg files, see scripts/fetch-icons.sh).
package icons

import (
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Index is the set of available icons. It is read once at startup; the
// collection is baked into the image and never changes while running.
type Index struct {
	dir   string
	names []string // sorted
	set   map[string]struct{}
}

// Load scans dir for *.svg files. A missing directory is not an error: the
// index is simply empty and links fall back to a letter.
func Load(dir string) *Index {
	idx := &Index{dir: dir, set: map[string]struct{}{}}

	entries, err := os.ReadDir(dir)
	if err != nil {
		slog.Warn("icon directory not readable, no icons will be available", "dir", dir, "err", err)
		return idx
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".svg")
		if !ok || e.IsDir() {
			continue
		}
		idx.names = append(idx.names, name)
		idx.set[name] = struct{}{}
	}
	sort.Strings(idx.names)
	slog.Info("icons loaded", "dir", dir, "count", len(idx.names))
	return idx
}

// Has reports whether an icon with this name exists.
func (i *Index) Has(name string) bool {
	_, ok := i.set[name]
	return ok
}

// Names returns all icon names, sorted. The slice must not be modified.
func (i *Index) Names() []string { return i.names }

// Read returns the SVG for name and its modification time. Only names that
// are in the index are served, which rules out path traversal.
func (i *Index) Read(name string) ([]byte, time.Time, bool) {
	if !i.Has(name) {
		return nil, time.Time{}, false
	}
	p := filepath.Join(i.dir, name+".svg")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	fi, err := os.Stat(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	return b, fi.ModTime(), true
}
