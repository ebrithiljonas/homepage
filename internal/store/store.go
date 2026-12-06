package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ErrConflict is returned by Save when the document changed since it was read.
var ErrConflict = errors.New("data was changed in the meantime, reload and try again")

// Store keeps the document in memory and persists it to a JSON file.
// The file is re-read when it changes on disk, so manual edits show up
// without a restart.
type Store struct {
	path string

	mu   sync.Mutex
	data Data
	gen  uint64 // bumped on every (re)load, used as cache key by callers
	mod  time.Time
	size int64
}

// Open loads the file at path, creating it with Default() if it does not exist.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := s.write(Default()); err != nil {
			return nil, fmt.Errorf("create default data: %w", err)
		}
		slog.Info("created default data file", "path", path)
	}
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// Snapshot returns the current document and a generation number that changes
// whenever the document does. The returned value must be treated as read-only.
func (s *Store) Snapshot() (Data, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if fi, err := os.Stat(s.path); err == nil && (!fi.ModTime().Equal(s.mod) || fi.Size() != s.size) {
		if err := s.reload(); err != nil {
			// Keep serving the last good version; remember the stamp so we
			// do not log the same broken file on every request.
			slog.Error("ignoring invalid data file", "path", s.path, "err", err)
			s.mod, s.size = fi.ModTime(), fi.Size()
		}
	}
	return s.data, s.gen
}

// Save validates and stores d. d.Version must equal the current version,
// otherwise ErrConflict is returned. It returns the stored document.
func (s *Store) Save(d Data) (Data, error) {
	if err := d.Validate(); err != nil {
		return Data{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if d.Version != s.data.Version {
		return Data{}, ErrConflict
	}
	d.Version++
	if err := s.write(d); err != nil {
		return Data{}, err
	}
	if err := s.reload(); err != nil {
		return Data{}, err
	}
	return s.data, nil
}

// reload reads and validates the file. Callers must hold s.mu (or be in Open).
func (s *Store) reload() error {
	fi, err := os.Stat(s.path)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("parse %s: %w", s.path, err)
	}
	if err := d.Validate(); err != nil {
		return fmt.Errorf("invalid %s: %w", s.path, err)
	}
	s.data, s.mod, s.size = d, fi.ModTime(), fi.Size()
	s.gen++
	return nil
}

// write atomically replaces the file: write a temp file, sync, rename.
func (s *Store) write(d Data) error {
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".data-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(raw); err != nil {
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
	return os.Rename(tmp.Name(), s.path)
}
