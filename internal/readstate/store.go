package readstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/nav-shubham/icai-go/internal/fsutil"
)

const stateFileName = "read_articles.json"

// Entry matches the object shape used by app.py and the frontend.
type Entry struct {
	IsRead bool `json:"isRead"`
	Page   int  `json:"page"`
}

// Store persists read/unread state and last-read page in ToolData.
type Store struct {
	mu      sync.RWMutex
	dataDir string
	entries map[string]Entry
}

// Open loads read state from dataDir/read_articles.json. If it does not exist
// yet and legacyPath (library/scratch/read_articles.json) exists, the legacy
// file is imported once (without modifying it) and written atomically to dataDir.
func Open(dataDir, legacyPath string) (*Store, error) {
	s := &Store{
		dataDir: dataDir,
		entries: make(map[string]Entry),
	}

	targetPath := filepath.Join(dataDir, stateFileName)
	if _, err := os.Stat(targetPath); err == nil {
		entries, err := loadFile(targetPath)
		if err != nil {
			return nil, fmt.Errorf("load read state %s: %w", targetPath, err)
		}
		s.entries = entries
		return s, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("stat read state %s: %w", targetPath, err)
	}

	if legacyPath != "" {
		if _, err := os.Stat(legacyPath); err == nil {
			entries, err := loadFile(legacyPath)
			if err != nil {
				return nil, fmt.Errorf("import legacy read state %s: %w", legacyPath, err)
			}
			s.entries = entries
			if err := s.saveLocked(); err != nil {
				return nil, fmt.Errorf("persist imported read state: %w", err)
			}
			slog.Info("imported legacy read state", "from", legacyPath, "to", targetPath, "entries", len(entries))
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat legacy read state %s: %w", legacyPath, err)
		}
	}

	return s, nil
}

// loadFile parses read_articles.json supporting both legacy boolean values
// ("file.pdf": true) and object values ("file.pdf": {"isRead": true, "page": 8}).
func loadFile(path string) (map[string]Entry, error) {
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rawBytes, &raw); err != nil {
		return nil, err
	}
	result := make(map[string]Entry, len(raw))
	for filename, val := range raw {
		var b bool
		if err := json.Unmarshal(val, &b); err == nil {
			if b {
				result[filename] = Entry{IsRead: true, Page: 1}
			}
			continue
		}
		var e Entry
		if err := json.Unmarshal(val, &e); err == nil {
			if e.Page <= 0 {
				e.Page = 1
			}
			result[filename] = e
			continue
		}
		return nil, fmt.Errorf("invalid entry for %q: %s", filename, string(val))
	}
	return result, nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.entries, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal read state: %w", err)
	}
	data = append(data, '\n')
	return fsutil.WriteFileAtomic(s.dataDir, stateFileName, data, 0o600)
}

// Snapshot returns a copy of all read state entries.
func (s *Store) Snapshot() map[string]Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.entries)
}

// MarkRead sets isRead=true for filename, preserving any saved page number.
func (s *Store) MarkRead(filename string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[filename]
	if !ok {
		e = Entry{IsRead: true, Page: 1}
	} else {
		e.IsRead = true
		if e.Page <= 0 {
			e.Page = 1
		}
	}
	s.entries[filename] = e
	return s.saveLocked()
}

// ToggleRead flips isRead for filename and returns the resulting state.
func (s *Store) ToggleRead(filename string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[filename]
	if !ok {
		e = Entry{IsRead: true, Page: 1}
	} else {
		e.IsRead = !e.IsRead
		if e.Page <= 0 {
			e.Page = 1
		}
	}
	s.entries[filename] = e
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	return e.IsRead, nil
}

// SavePage saves page and preserves any existing read=true status.
func (s *Store) SavePage(filename string, page int, isRead bool) error {
	if page <= 0 {
		return fmt.Errorf("invalid page %d: must be >= 1", page)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.entries[filename]
	s.entries[filename] = Entry{
		IsRead: existing.IsRead || isRead,
		Page:   page,
	}
	return s.saveLocked()
}
