package icons

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`

// A 1x1 PNG.
var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xff\xff?\x00\x05\xfe\x02\xfe\xa7\x9a\xa0\xa0\x00\x00\x00\x00IEND\xaeB`\x82")

func newIndex(t *testing.T, bundled ...string) (*Index, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "bundled")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range bundled {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(svg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The custom directory does not exist yet, like on a fresh volume.
	custom := filepath.Join(root, "data", "icons")
	return Load(dir, custom), custom
}

func TestBundled(t *testing.T) {
	idx, _ := newIndex(t, "b.svg", "a.svg", "notes.txt", "c.png")

	if got, want := idx.Bundled(), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Bundled = %v, want %v", got, want)
	}
	if idx.URL("a") != "/icons/a.svg" || idx.URL("c") != "" || idx.URL("../a") != "" {
		t.Fatalf("unexpected URLs: %q %q %q", idx.URL("a"), idx.URL("c"), idx.URL("../a"))
	}
}

func TestMissingDirs(t *testing.T) {
	idx := Load(filepath.Join(t.TempDir(), "nope"), filepath.Join(t.TempDir(), "nope"))
	if len(idx.Bundled()) != 0 || len(idx.Custom()) != 0 || idx.URL("x") != "" {
		t.Fatal("expected an empty index")
	}
}

func TestAddFormats(t *testing.T) {
	idx, dir := newIndex(t)

	for _, tt := range []struct {
		name, ext string
		data      []byte
	}{
		{"vector", "svg", []byte(svg)},
		{"bom", "svg", append([]byte("\xef\xbb\xbf"), svg...)},
		{"xml-header", "svg", []byte(`<?xml version="1.0"?><!-- c --><svg xmlns="http://www.w3.org/2000/svg"/>`)},
		{"raster", "png", png},
	} {
		e, replaced, err := idx.Add(tt.name, tt.data)
		if err != nil || replaced != "" || e.Ext != tt.ext {
			t.Fatalf("Add(%s) = %+v, %q, %v", tt.name, e, replaced, err)
		}
		if _, err := os.Stat(filepath.Join(dir, tt.name+"."+tt.ext)); err != nil {
			t.Fatalf("file for %s not written: %v", tt.name, err)
		}
	}
	if !strings.HasPrefix(idx.URL("raster"), "/icons/raster.png?v=") {
		t.Fatalf("custom URL should carry a version: %q", idx.URL("raster"))
	}
}

func TestAddRejects(t *testing.T) {
	idx, dir := newIndex(t)

	tests := []struct {
		name, icon string
		data       []byte
	}{
		{"html page", "x", []byte("<html><body>hi</body></html>")},
		{"svg inside html", "x", []byte("<html><svg></svg></html>")},
		{"text", "x", []byte("hello")},
		{"empty", "x", nil},
		{"truncated svg", "x", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><g>`)},
		{"script", "x", []byte("#!/bin/sh\necho hi\n")},
		{"too large", "x", []byte(`<svg>` + strings.Repeat("<g/>", MaxIconBytes) + `</svg>`)},
		{"path traversal", "../evil", []byte(svg)},
		{"slash", "a/b", []byte(svg)},
		{"dot", "a.b", []byte(svg)},
		{"uppercase", "Logo", []byte(svg)},
		{"empty name", "", []byte(svg)},
		{"long name", strings.Repeat("a", 65), []byte(svg)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := idx.Add(tt.icon, tt.data)
			var inv *InvalidError
			if !errors.As(err, &inv) {
				t.Fatalf("err = %v, want *InvalidError", err)
			}
		})
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("rejected uploads left files behind: %v", entries)
	}
}

func TestReplaceAndOverride(t *testing.T) {
	idx, dir := newIndex(t, "jellyfin.svg")

	// Same name as a bundled icon: custom wins and the caller is told.
	e, replaced, err := idx.Add("jellyfin", png)
	if err != nil || replaced != "bundled" || e.Ext != "png" {
		t.Fatalf("Add = %+v, %q, %v", e, replaced, err)
	}
	if got, _ := idx.Lookup("jellyfin"); !got.Custom || got.Ext != "png" {
		t.Fatalf("custom icon does not take precedence: %+v", got)
	}

	// Replacing with another format removes the old file.
	if _, replaced, err := idx.Add("jellyfin", []byte(svg)); err != nil || replaced != "custom" {
		t.Fatalf("second Add: %q %v", replaced, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "jellyfin.png")); !os.IsNotExist(err) {
		t.Fatal("old format was not removed")
	}

	// Removing the custom icon brings the bundled one back.
	if err := idx.Remove("jellyfin"); err != nil {
		t.Fatal(err)
	}
	if got, ok := idx.Lookup("jellyfin"); !ok || got.Custom {
		t.Fatalf("bundled icon not restored: %+v %v", got, ok)
	}
	if err := idx.Remove("jellyfin"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removing a bundled icon: err = %v, want ErrNotExist", err)
	}
}

func TestLimit(t *testing.T) {
	idx, _ := newIndex(t)
	for i := 0; i < MaxCustom; i++ {
		if _, _, err := idx.Add(fmt.Sprintf("icon-%d", i), []byte(svg)); err != nil {
			t.Fatalf("icon %d: %v", i, err)
		}
	}
	if n := len(idx.Custom()); n != MaxCustom {
		t.Fatalf("have %d custom icons, want %d", n, MaxCustom)
	}
	if _, _, err := idx.Add("one-too-many", []byte(svg)); err == nil {
		t.Fatal("limit not enforced")
	}
	// Replacing an existing one is still fine.
	if _, _, err := idx.Add(idx.Custom()[0].Name, []byte(svg)); err != nil {
		t.Fatalf("replace at the limit: %v", err)
	}
}

func TestRefreshPicksUpManualChanges(t *testing.T) {
	idx, dir := newIndex(t)
	gen := idx.Generation()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "by-hand.svg"), []byte(svg), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	os.Chtimes(dir, future, future)
	os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("x"), 0o644)

	idx.Refresh()
	if idx.URL("by-hand") == "" || idx.Generation() == gen {
		t.Fatal("manually added icon was not picked up")
	}
	if idx.URL("ignored") != "" {
		t.Fatal("unsupported file was indexed")
	}
}
