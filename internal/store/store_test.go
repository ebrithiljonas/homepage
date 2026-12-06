package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenCreatesDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "data.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := s.Snapshot()
	if d.Theme != DefaultTheme || len(d.Groups) == 0 {
		t.Fatalf("unexpected default data: %+v", d)
	}
}

func TestSaveBumpsVersionAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d, gen := s.Snapshot()
	d.Title = "Changed"
	saved, err := s.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != d.Version+1 {
		t.Fatalf("version = %d, want %d", saved.Version, d.Version+1)
	}
	if _, gen2 := s.Snapshot(); gen2 == gen {
		t.Fatal("generation did not change after save")
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := reopened.Snapshot(); got.Title != "Changed" {
		t.Fatalf("title = %q after reopen", got.Title)
	}
}

func TestSaveDetectsStaleVersion(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, _ := s.Snapshot()
	if _, err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(d); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}

func TestSnapshotPicksUpManualEdits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, gen := s.Snapshot()

	edited := `{"version":1,"title":"By hand","theme":"tokyo-night","groups":[]}`
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}

	d, gen2 := s.Snapshot()
	if d.Title != "By hand" || gen2 == gen {
		t.Fatalf("manual edit not picked up: %+v (gen %d -> %d)", d, gen, gen2)
	}

	// A broken edit must not replace the last good data.
	if err := os.WriteFile(path, []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, future.Add(time.Hour), future.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.Snapshot(); d.Title != "By hand" {
		t.Fatalf("broken file replaced data: %+v", d)
	}
}

func TestValidate(t *testing.T) {
	ok := func() Data {
		return Data{Title: "T", Theme: DefaultTheme, Groups: []Group{
			{Name: "G", Links: []Link{{Name: "L", URL: "https://example.com", Icon: "jellyfin"}}},
		}}
	}
	tests := []struct {
		name    string
		mutate  func(*Data)
		wantErr string // empty = valid
	}{
		{"valid", func(*Data) {}, ""},
		{"icon url", func(d *Data) { d.Groups[0].Links[0].Icon = "https://x.org/a.png" }, ""},
		{"no icon", func(d *Data) { d.Groups[0].Links[0].Icon = "" }, ""},
		{"empty title", func(d *Data) { d.Title = " " }, "title"},
		{"empty group name", func(d *Data) { d.Groups[0].Name = "" }, "name"},
		{"empty link name", func(d *Data) { d.Groups[0].Links[0].Name = "" }, "name"},
		{"javascript url", func(d *Data) { d.Groups[0].Links[0].URL = "javascript:alert(1)" }, "http"},
		{"no host", func(d *Data) { d.Groups[0].Links[0].URL = "https://" }, "host"},
		{"path traversal icon", func(d *Data) { d.Groups[0].Links[0].Icon = "../secret" }, "icon"},
		{"too long", func(d *Data) { d.Title = strings.Repeat("x", 300) }, "too long"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := ok()
			tt.mutate(&d)
			err := d.Validate()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
