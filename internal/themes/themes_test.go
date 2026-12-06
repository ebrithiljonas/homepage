package themes

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"
)

func TestRegistry(t *testing.T) {
	builtin := fstest.MapFS{
		"tokyo-night.css": {Data: []byte("builtin")},
		"readme.txt":      {Data: []byte("ignored")},
	}
	dir := t.TempDir()
	r := New(dir, builtin)

	if css, stamp, err := r.CSS("tokyo-night"); err != nil || css != "builtin" || !stamp.IsZero() {
		t.Fatalf("builtin: %q %v %v", css, stamp, err)
	}

	// Files in the directory are picked up without restart and override built-ins.
	os.WriteFile(filepath.Join(dir, "gruvbox.css"), []byte("custom"), 0o644)
	os.WriteFile(filepath.Join(dir, "tokyo-night.css"), []byte("override"), 0o644)
	if css, stamp, err := r.CSS("gruvbox"); err != nil || css != "custom" || stamp.IsZero() {
		t.Fatalf("custom: %q %v %v", css, stamp, err)
	}
	if css, _, _ := r.CSS("tokyo-night"); css != "override" {
		t.Fatalf("override: %q", css)
	}
	if r.Stamp("gruvbox").IsZero() {
		t.Fatal("expected a stamp for a custom theme")
	}

	if got, want := r.List(), []string{"gruvbox", "tokyo-night"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %v, want %v", got, want)
	}

	for _, bad := range []string{"missing", "../etc/passwd", "", "Upper"} {
		if _, _, err := r.CSS(bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("CSS(%q) err = %v, want ErrNotFound", bad, err)
		}
	}
}
