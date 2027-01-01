package index

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"
)

// ErrNotFound is returned when journal_index.json does not exist.
var ErrNotFound = errors.New("journal index not found")

// Snapshot holds cached raw and gzip-compressed JSON bytes along with an ETag.
type Snapshot struct {
	Raw     []byte
	Gzipped []byte
	ETag    string
}

// Store serves journal_index.json and reloads it whenever size or mtime changes.
type Store struct {
	path string

	mu      sync.RWMutex
	modTime time.Time
	size    int64
	snap    *Snapshot
}

// NewStore creates an index store pointing at path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Get returns the current index snapshot, reloading if the file changed on disk.
func (s *Store) Get() (*Snapshot, error) {
	info, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("stat index %s: %w", s.path, err)
	}

	s.mu.RLock()
	if s.snap != nil && s.size == info.Size() && s.modTime.Equal(info.ModTime()) {
		snap := s.snap
		s.mu.RUnlock()
		return snap, nil
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	// Re-stat under write lock to avoid redundant reloads.
	info, err = os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("stat index %s: %w", s.path, err)
	}
	if s.snap != nil && s.size == info.Size() && s.modTime.Equal(info.ModTime()) {
		return s.snap, nil
	}

	raw, err := os.ReadFile(s.path)
	if err != nil {
		if s.snap != nil {
			slog.Warn("failed to reload journal index, serving cached copy", "path", s.path, "error", err)
			return s.snap, nil
		}
		return nil, fmt.Errorf("read index %s: %w", s.path, err)
	}
	if !json.Valid(raw) {
		if s.snap != nil {
			slog.Warn("journal index contains invalid JSON, serving cached copy", "path", s.path)
			return s.snap, nil
		}
		return nil, fmt.Errorf("invalid JSON in %s", s.path)
	}

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, fmt.Errorf("gzip index: %w", err)
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("close gzip index: %w", err)
	}

	snap := &Snapshot{
		Raw:     raw,
		Gzipped: buf.Bytes(),
		ETag:    fmt.Sprintf("\"%x-%x\"", info.Size(), info.ModTime().UnixNano()),
	}
	s.snap = snap
	s.size = info.Size()
	s.modTime = info.ModTime()
	return snap, nil
}
