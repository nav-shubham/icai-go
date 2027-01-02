package userdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nav-shubham/icai-go/internal/fsutil"
	"github.com/nav-shubham/icai-go/internal/library"
)

const (
	stateFileName = "study_data.json"
	backupSubDir  = "backups/state"
)

// ErrInvalidKey indicates a malformed category or relative path.
var ErrInvalidKey = errors.New("invalid article key")

// PageBookmark records a bookmarked page inside an article PDF.
type PageBookmark struct {
	Page  int    `json:"page"`
	Label string `json:"label"`
}

// ArticleMeta stores per-article study metadata keyed by "<category>/<relative_path>".
// ReadAt is only populated when the user explicitly marks an article read in icai-go;
// imported read entries without a date intentionally leave ReadAt empty.
type ArticleMeta struct {
	Bookmarked    bool           `json:"bookmarked,omitempty"`
	PageBookmarks []PageBookmark `json:"pageBookmarks,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
	Notes         string         `json:"notes,omitempty"`
	ReadAt        string         `json:"readAt,omitempty"`
	LastOpenedAt  string         `json:"lastOpenedAt,omitempty"`
}

// ItemRef identifies an article by category and relative path.
type ItemRef struct {
	Category string `json:"category"`
	Filename string `json:"filename"`
}

// OpenTab represents a persisted reader tab and its last viewed page.
type OpenTab struct {
	Category string `json:"category"`
	Filename string `json:"filename"`
	Page     int    `json:"page"`
}

// State is the serialized shape of study_data.json.
type State struct {
	Articles    map[string]ArticleMeta `json:"articles"`
	ReadingList []ItemRef              `json:"readingList"`
	OpenTabs    []OpenTab              `json:"openTabs"`
	ActiveTab   *ItemRef               `json:"activeTab,omitempty"`
}

// Store persists bookmarks, tags, notes, reading list, open tabs, and read dates
// in ToolData/icai/study_data.json with atomic writes and dated daily backups.
type Store struct {
	mu      sync.RWMutex
	dataDir string
	now     func() time.Time
	state   State
}

// Open loads study_data.json from dataDir, creating an empty state if absent.
func Open(dataDir string) (*Store, error) {
	s := &Store{
		dataDir: dataDir,
		now:     time.Now,
		state:   emptyState(),
	}

	targetPath := filepath.Join(dataDir, stateFileName)
	raw, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read %s: %w", targetPath, err)
	}

	var loaded State
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return nil, fmt.Errorf("parse %s: %w", targetPath, err)
	}
	if loaded.Articles == nil {
		loaded.Articles = make(map[string]ArticleMeta)
	}
	if loaded.ReadingList == nil {
		loaded.ReadingList = []ItemRef{}
	}
	if loaded.OpenTabs == nil {
		loaded.OpenTabs = []OpenTab{}
	}
	s.state = loaded
	return s, nil
}

// SetClock overrides the clock used for backups and timestamps (for tests).
func (s *Store) SetClock(fn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fn != nil {
		s.now = fn
	}
}

func emptyState() State {
	return State{
		Articles:    make(map[string]ArticleMeta),
		ReadingList: []ItemRef{},
		OpenTabs:    []OpenTab{},
	}
}

// ArticleKey validates category and relative path and returns "<category>/<relpath>"
// using forward slashes.
func ArticleKey(category, filename string) (string, string, error) {
	cat := strings.TrimSpace(category)
	if !library.IsValidCategory(cat) {
		return "", "", fmt.Errorf("%w: unknown category %q", ErrInvalidKey, category)
	}
	rel := strings.TrimSpace(filename)
	if rel == "" || strings.ContainsRune(rel, 0) || strings.Contains(rel, `\`) {
		return "", "", fmt.Errorf("%w: invalid filename %q", ErrInvalidKey, filename)
	}
	if strings.HasPrefix(rel, "/") {
		return "", "", fmt.Errorf("%w: absolute path %q", ErrInvalidKey, filename)
	}
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", "", fmt.Errorf("%w: traversal path %q", ErrInvalidKey, filename)
	}
	return cat + "/" + cleaned, cleaned, nil
}

// Snapshot returns a deep copy of the current state.
func (s *Store) Snapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()

	articles := make(map[string]ArticleMeta, len(s.state.Articles))
	for k, v := range s.state.Articles {
		cp := ArticleMeta{
			Bookmarked:   v.Bookmarked,
			Notes:        v.Notes,
			ReadAt:       v.ReadAt,
			LastOpenedAt: v.LastOpenedAt,
		}
		if len(v.PageBookmarks) > 0 {
			cp.PageBookmarks = slices.Clone(v.PageBookmarks)
		}
		if len(v.Tags) > 0 {
			cp.Tags = slices.Clone(v.Tags)
		}
		articles[k] = cp
	}
	var active *ItemRef
	if s.state.ActiveTab != nil {
		ref := *s.state.ActiveTab
		active = &ref
	}
	return State{
		Articles:    articles,
		ReadingList: slices.Clone(s.state.ReadingList),
		OpenTabs:    slices.Clone(s.state.OpenTabs),
		ActiveTab:   active,
	}
}

func (s *Store) backupOncePerDayLocked() error {
	targetPath := filepath.Join(s.dataDir, stateFileName)
	existing, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read existing state for backup: %w", err)
	}

	bdir := filepath.Join(s.dataDir, filepath.FromSlash(backupSubDir))
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return fmt.Errorf("create state backup dir: %w", err)
	}
	day := s.now().UTC().Format("2006-01-02")
	bname := fmt.Sprintf("study_data-%s.json", day)
	bpath := filepath.Join(bdir, bname)
	if _, err := os.Stat(bpath); err == nil {
		return nil // Daily backup already captured.
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat daily backup %s: %w", bpath, err)
	}
	if err := fsutil.WriteFileAtomic(bdir, bname, existing, 0o600); err != nil {
		return fmt.Errorf("write daily backup %s: %w", bpath, err)
	}
	return nil
}

func (s *Store) saveLocked() error {
	if err := s.backupOncePerDayLocked(); err != nil {
		slog.Warn("failed to create dated backup of study_data.json", "error", err)
	}
	if s.state.Articles == nil {
		s.state.Articles = make(map[string]ArticleMeta)
	}
	if s.state.ReadingList == nil {
		s.state.ReadingList = []ItemRef{}
	}
	if s.state.OpenTabs == nil {
		s.state.OpenTabs = []OpenTab{}
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal study state: %w", err)
	}
	data = append(data, '\n')
	return fsutil.WriteFileAtomic(s.dataDir, stateFileName, data, 0o600)
}

func isMetaEmpty(m ArticleMeta) bool {
	return !m.Bookmarked && len(m.PageBookmarks) == 0 && len(m.Tags) == 0 &&
		m.Notes == "" && m.ReadAt == "" && m.LastOpenedAt == ""
}

// UpdateMeta updates bookmarks, tags, and notes for an article while preserving
// readAt and lastOpenedAt timestamps.
func (s *Store) UpdateMeta(category, filename string, bookmarked bool, pageBookmarks []PageBookmark, tags []string, notes string) (string, ArticleMeta, error) {
	key, _, err := ArticleKey(category, filename)
	if err != nil {
		return "", ArticleMeta{}, err
	}

	normBM := make([]PageBookmark, 0, len(pageBookmarks))
	for _, b := range pageBookmarks {
		if b.Page <= 0 {
			continue
		}
		normBM = append(normBM, PageBookmark{
			Page:  b.Page,
			Label: strings.TrimSpace(b.Label),
		})
	}

	seenTags := make(map[string]struct{}, len(tags))
	normTags := make([]string, 0, len(tags))
	for _, raw := range tags {
		tg := strings.ToLower(strings.TrimSpace(raw))
		if tg == "" {
			continue
		}
		if _, dup := seenTags[tg]; dup {
			continue
		}
		seenTags[tg] = struct{}{}
		normTags = append(normTags, tg)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.state.Articles[key]
	cur.Bookmarked = bookmarked
	cur.PageBookmarks = normBM
	cur.Tags = normTags
	cur.Notes = notes

	if isMetaEmpty(cur) {
		delete(s.state.Articles, key)
	} else {
		s.state.Articles[key] = cur
	}
	if err := s.saveLocked(); err != nil {
		return "", ArticleMeta{}, err
	}
	return key, cur, nil
}

// SetReadAt records an explicit read date when transitioning to read, or clears
// ReadAt when marked unread. Existing ReadAt values are preserved if already set.
func (s *Store) SetReadAt(category, filename string, isRead bool) (string, error) {
	key, _, err := ArticleKey(category, filename)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.state.Articles[key]
	if isRead {
		if cur.ReadAt == "" {
			cur.ReadAt = s.now().UTC().Format(time.RFC3339)
		}
	} else {
		cur.ReadAt = ""
	}
	if isMetaEmpty(cur) {
		delete(s.state.Articles, key)
	} else {
		s.state.Articles[key] = cur
	}
	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return cur.ReadAt, nil
}

// SetReadingList replaces the ordered reading list after validating every entry.
func (s *Store) SetReadingList(items []ItemRef) ([]ItemRef, error) {
	seen := make(map[string]struct{}, len(items))
	norm := make([]ItemRef, 0, len(items))
	for _, it := range items {
		key, cleaned, err := ArticleKey(it.Category, it.Filename)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		norm = append(norm, ItemRef{Category: strings.TrimSpace(it.Category), Filename: cleaned})
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.ReadingList = norm
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return slices.Clone(norm), nil
}

// SetTabs persists open article tabs, remembered pages, and the active tab.
func (s *Store) SetTabs(tabs []OpenTab, active *ItemRef) error {
	seen := make(map[string]struct{}, len(tabs))
	norm := make([]OpenTab, 0, len(tabs))
	for _, t := range tabs {
		key, cleaned, err := ArticleKey(t.Category, t.Filename)
		if err != nil {
			return err
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		page := t.Page
		if page <= 0 {
			page = 1
		}
		norm = append(norm, OpenTab{
			Category: strings.TrimSpace(t.Category),
			Filename: cleaned,
			Page:     page,
		})
	}

	var normActive *ItemRef
	if active != nil {
		key, cleaned, err := ArticleKey(active.Category, active.Filename)
		if err != nil {
			return err
		}
		if _, ok := seen[key]; ok {
			normActive = &ItemRef{Category: strings.TrimSpace(active.Category), Filename: cleaned}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	nowStr := s.now().UTC().Format(time.RFC3339)
	s.state.OpenTabs = norm
	s.state.ActiveTab = normActive
	if normActive != nil {
		key := normActive.Category + "/" + normActive.Filename
		cur := s.state.Articles[key]
		cur.LastOpenedAt = nowStr
		s.state.Articles[key] = cur
	}
	return s.saveLocked()
}
