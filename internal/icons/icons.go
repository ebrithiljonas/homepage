// Package icons indexes the available icons: the read-only collection baked
// into the image (SVGs, see scripts/fetch-icons.sh) and the custom icons the
// user uploads, which live in the data volume and survive container updates.
package icons

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// MaxIconBytes is the size limit of one uploaded icon.
	MaxIconBytes = 512 << 10
	// MaxCustom caps the number of uploaded icons, since there is no login.
	MaxCustom = 200
)

var customName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// InvalidError means the upload itself is not acceptable. Its message is
// meant to be shown to the user.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// Entry is one icon file.
type Entry struct {
	Name   string
	Path   string
	Ext    string // svg, png, webp or jpg
	Mod    time.Time
	Size   int64
	Custom bool
}

// URL is where the icon is served. Custom icons carry a version so that a
// replaced icon is not shown from the browser cache.
func (e Entry) URL() string {
	u := "/icons/" + e.Name + "." + e.Ext
	if e.Custom {
		u += fmt.Sprintf("?v=%d", e.Mod.Unix())
	}
	return u
}

// Index is the set of available icons. Custom icons win over bundled ones
// with the same name.
type Index struct {
	customDir string

	bundled      map[string]Entry
	bundledNames []string // sorted

	mu        sync.RWMutex
	custom    map[string]Entry
	customMod time.Time // modification time of customDir at the last scan
	gen       uint64
}

// Load reads the bundled directory once. A missing directory is not an
// error: the index is simply empty and links fall back to a letter. The
// custom directory is scanned now and again whenever it changes.
func Load(bundledDir, customDir string) *Index {
	idx := &Index{
		customDir: customDir,
		bundled:   map[string]Entry{},
		custom:    map[string]Entry{},
	}

	entries, err := os.ReadDir(bundledDir)
	if err != nil {
		slog.Warn("icon directory not readable, no bundled icons available", "dir", bundledDir, "err", err)
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".svg")
		if !ok || e.IsDir() {
			continue
		}
		idx.bundled[name] = Entry{Name: name, Path: filepath.Join(bundledDir, e.Name()), Ext: "svg"}
		idx.bundledNames = append(idx.bundledNames, name)
	}
	sort.Strings(idx.bundledNames)

	idx.mu.Lock()
	idx.scan()
	idx.mu.Unlock()
	slog.Info("icons loaded", "bundled", len(idx.bundled), "custom", len(idx.custom), "custom_dir", customDir)
	return idx
}

// Refresh rescans the custom directory if it changed on disk, so icons that
// are copied in by hand show up without a restart.
func (i *Index) Refresh() {
	fi, err := os.Stat(i.customDir)
	i.mu.Lock()
	defer i.mu.Unlock()
	switch {
	case err != nil && len(i.custom) > 0:
		i.scan()
	case err == nil && !fi.ModTime().Equal(i.customMod):
		i.scan()
	}
}

// scan reads the custom directory. Callers must hold i.mu.
func (i *Index) scan() {
	custom := map[string]Entry{}
	if fi, err := os.Stat(i.customDir); err == nil {
		i.customMod = fi.ModTime()
		entries, _ := os.ReadDir(i.customDir)
		for _, e := range entries {
			base, ext, ok := strings.Cut(e.Name(), ".")
			if !ok || e.IsDir() || !customName.MatchString(base) || !validExt(ext) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			custom[base] = Entry{
				Name: base, Path: filepath.Join(i.customDir, e.Name()), Ext: ext,
				Mod: info.ModTime(), Size: info.Size(), Custom: true,
			}
		}
	} else {
		i.customMod = time.Time{}
	}
	i.custom = custom
	i.gen++
}

func validExt(ext string) bool {
	return ext == "svg" || ext == "png" || ext == "webp" || ext == "jpg"
}

// Generation changes whenever the set of icons does.
func (i *Index) Generation() uint64 {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.gen
}

// Lookup finds an icon by name; custom icons take precedence.
func (i *Index) Lookup(name string) (Entry, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.lookup(name)
}

func (i *Index) lookup(name string) (Entry, bool) {
	if e, ok := i.custom[name]; ok {
		return e, true
	}
	e, ok := i.bundled[name]
	return e, ok
}

// URL returns where the icon is served, or "" if there is no such icon.
func (i *Index) URL(name string) string {
	if e, ok := i.Lookup(name); ok {
		return e.URL()
	}
	return ""
}

// Bundled returns the names of the bundled icons, sorted. Read-only.
func (i *Index) Bundled() []string { return i.bundledNames }

// Custom returns the uploaded icons, sorted by name.
func (i *Index) Custom() []Entry {
	i.mu.RLock()
	defer i.mu.RUnlock()
	out := make([]Entry, 0, len(i.custom))
	for _, e := range i.custom {
		out = append(out, e)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

// Add stores an uploaded icon under name, replacing a custom icon of the
// same name. replaced is "custom" or "bundled" if the name was taken.
func (i *Index) Add(name string, data []byte) (e Entry, replaced string, err error) {
	if !customName.MatchString(name) {
		return Entry{}, "", &InvalidError{"icon name may only contain a-z, 0-9 and dashes (max 64 characters)"}
	}
	if len(data) > MaxIconBytes {
		return Entry{}, "", &InvalidError{fmt.Sprintf("icon is too large (max %d KB)", MaxIconBytes>>10)}
	}
	ext, err := detect(data)
	if err != nil {
		return Entry{}, "", err
	}

	i.mu.Lock()
	defer i.mu.Unlock()

	if _, taken := i.custom[name]; taken {
		replaced = "custom"
	} else if _, taken := i.bundled[name]; taken {
		replaced = "bundled"
	}
	if replaced != "custom" && len(i.custom) >= MaxCustom {
		return Entry{}, "", &InvalidError{fmt.Sprintf("too many custom icons (max %d), delete some first", MaxCustom)}
	}

	if err := os.MkdirAll(i.customDir, 0o755); err != nil {
		return Entry{}, "", err
	}
	if err := writeAtomic(filepath.Join(i.customDir, name+"."+ext), data); err != nil {
		return Entry{}, "", err
	}
	// The name may have been used with another format before.
	for _, other := range []string{"svg", "png", "webp", "jpg"} {
		if other != ext {
			os.Remove(filepath.Join(i.customDir, name+"."+other))
		}
	}
	i.scan()
	return i.custom[name], replaced, nil
}

// Remove deletes an uploaded icon. Bundled icons cannot be removed.
func (i *Index) Remove(name string) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	e, ok := i.custom[name]
	if !ok {
		return os.ErrNotExist
	}
	if err := os.Remove(e.Path); err != nil {
		return err
	}
	i.scan()
	return nil
}

// writeAtomic writes a temp file next to path and renames it into place.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".upload-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
