package icons

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIndex(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"b.svg": "<svg/>", "a.svg": "<svg/>", "notes.txt": "x", "c.png": "x",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idx := Load(dir)

	if got, want := idx.Names(), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Names = %v, want %v", got, want)
	}
	if !idx.Has("a") || idx.Has("c") || idx.Has("../a") {
		t.Fatal("Has gave a wrong answer")
	}
	if b, _, ok := idx.Read("a"); !ok || string(b) != "<svg/>" {
		t.Fatalf("Read(a) = %q, %v", b, ok)
	}
	if _, _, ok := idx.Read("../icons_test"); ok {
		t.Fatal("Read must only serve indexed names")
	}
}

func TestMissingDir(t *testing.T) {
	idx := Load(filepath.Join(t.TempDir(), "nope"))
	if len(idx.Names()) != 0 || idx.Has("x") {
		t.Fatal("expected an empty index")
	}
}
