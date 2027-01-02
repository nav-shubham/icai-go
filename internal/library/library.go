package library

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nav-shubham/icai-go/internal/fsutil"
)

var (
	// ErrInvalidCategory indicates an unknown category key.
	ErrInvalidCategory = errors.New("invalid category")
	// ErrInvalidFilename indicates an unsafe or malformed filename.
	ErrInvalidFilename = errors.New("invalid filename")
	// ErrNotFound indicates the requested PDF does not exist in the category folders.
	ErrNotFound = errors.New("pdf not found")
	// ErrInvalidPDF indicates uploaded bytes are not a complete PDF document.
	ErrInvalidPDF = errors.New("invalid PDF bytes received")
)

const pdfEOFTailWindow = 1024

// IsValidPDF verifies that data starts with a %PDF header and contains a %%EOF
// marker near the end of the file so truncated uploads are rejected.
func IsValidPDF(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return false
	}
	tail := data
	if len(tail) > pdfEOFTailWindow {
		tail = tail[len(tail)-pdfEOFTailWindow:]
	}
	return bytes.Contains(tail, []byte("%%EOF"))
}

// IsValidCategory reports whether category is a known library category key.
func IsValidCategory(category string) bool {
	_, ok := categoryFolders[category]
	return ok
}

var categoryFolders = map[string][]string{
	"student":   {"students_journal"},
	"member":    {filepath.Join("members_journal", "parts")},
	"cs_member": {"cs_journal"},
	"expert":    {filepath.Join("expert_opinions_volumes", "parts"), "expert_opinions"},
}

// Library provides os.Root-confined access to category PDF directories and
// safe annotation overwrites with one-time backups in ToolData.
type Library struct {
	roots     map[string][]*os.Root
	backupDir string

	lockMu    sync.Mutex
	fileLocks map[string]*sync.Mutex
}

// Open opens an os.Root for every existing category folder under libraryDir.
// Missing optional category folders are skipped and return ErrNotFound on lookup.
func Open(libraryDir, dataDir string) (*Library, error) {
	lib := &Library{
		roots:     make(map[string][]*os.Root, len(categoryFolders)),
		backupDir: filepath.Join(dataDir, "backups"),
		fileLocks: make(map[string]*sync.Mutex),
	}

	for category, relDirs := range categoryFolders {
		var opened []*os.Root
		for _, rel := range relDirs {
			full := filepath.Join(libraryDir, rel)
			info, err := os.Stat(full)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				_ = lib.Close()
				return nil, fmt.Errorf("stat category folder %s: %w", full, err)
			}
			if !info.IsDir() {
				continue
			}
			r, err := os.OpenRoot(full)
			if err != nil {
				_ = lib.Close()
				return nil, fmt.Errorf("open root %s: %w", full, err)
			}
			opened = append(opened, r)
		}
		lib.roots[category] = opened
	}

	return lib, nil
}

// Close closes all opened os.Root handles.
func (l *Library) Close() error {
	var firstErr error
	for _, list := range l.roots {
		for _, r := range list {
			if err := r.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// ValidateFilename rejects traversal segments, path separators, NUL bytes, and empty names.
func ValidateFilename(name string) error {
	if name == "" || name == "." || name == ".." {
		return ErrInvalidFilename
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return ErrInvalidFilename
	}
	if path.Base(name) != name || filepath.Base(name) != name {
		return ErrInvalidFilename
	}
	return nil
}

// ComputeETag formats a strong ETag from file size and modification time.
func ComputeETag(info os.FileInfo) string {
	return fmt.Sprintf("\"%x-%x\"", info.Size(), info.ModTime().UnixNano())
}

// OpenPDF opens a regular PDF file confined to its category os.Root.
func (l *Library) OpenPDF(category, filename string) (*os.File, os.FileInfo, error) {
	roots, ok := l.roots[category]
	if !ok {
		return nil, nil, ErrInvalidCategory
	}
	if err := ValidateFilename(filename); err != nil {
		return nil, nil, err
	}

	for _, r := range roots {
		f, err := r.Open(filename)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "escapes from parent") {
				return nil, nil, ErrInvalidFilename
			}
			return nil, nil, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, nil, err
		}
		if !info.Mode().IsRegular() {
			_ = f.Close()
			return nil, nil, ErrNotFound
		}
		return f, info, nil
	}
	return nil, nil, ErrNotFound
}

func (l *Library) lockFile(category, filename string) func() {
	key := category + "/" + filename
	l.lockMu.Lock()
	mu, ok := l.fileLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		l.fileLocks[key] = mu
	}
	l.lockMu.Unlock()

	mu.Lock()
	return mu.Unlock
}

// OverwritePDF validates the %PDF header, backs up the original once to
// ToolData/icai/backups/<category>/<filename>, and atomically replaces the file
// inside its os.Root.
func (l *Library) OverwritePDF(category, filename string, data []byte) error {
	roots, ok := l.roots[category]
	if !ok {
		return ErrInvalidCategory
	}
	if err := ValidateFilename(filename); err != nil {
		return err
	}
	if !IsValidPDF(data) {
		return ErrInvalidPDF
	}

	unlock := l.lockFile(category, filename)
	defer unlock()

	var targetRoot *os.Root
	for _, r := range roots {
		info, err := r.Stat(filename)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if strings.Contains(err.Error(), "escapes from parent") {
				return ErrInvalidFilename
			}
			return err
		}
		if info.Mode().IsRegular() {
			targetRoot = r
			break
		}
	}
	if targetRoot == nil {
		return ErrNotFound
	}

	if err := l.ensureBackup(targetRoot, category, filename); err != nil {
		return fmt.Errorf("backup original PDF: %w", err)
	}

	if err := fsutil.WriteFileAtomicInRoot(targetRoot, filename, data, 0o644); err != nil {
		return fmt.Errorf("write updated PDF: %w", err)
	}
	return nil
}

func (l *Library) ensureBackup(targetRoot *os.Root, category, filename string) error {
	catBackupDir := filepath.Join(l.backupDir, category)
	if err := os.MkdirAll(catBackupDir, 0o700); err != nil {
		return err
	}
	backupPath := filepath.Join(catBackupDir, filename)
	if _, err := os.Stat(backupPath); err == nil {
		return nil // Already backed up before the first overwrite.
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	orig, err := targetRoot.ReadFile(filename)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(catBackupDir, filename, orig, 0o600)
}
