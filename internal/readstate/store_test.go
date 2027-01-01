package readstate_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nav-shubham/icai-go/internal/readstate"
)

func TestImportPythonReadStateOnce(t *testing.T) {
	dataDir := t.TempDir()
	legacyDir := t.TempDir()
	legacyPath := filepath.Join(legacyDir, "read_articles.json")

	legacyJSON := `{
  "legacy_read.pdf": true,
  "legacy_unread.pdf": false,
  "tracked_open.pdf": {"isRead": false, "page": 7},
  "tracked_done.pdf": {"isRead": true, "page": 12}
}`
	if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := readstate.Open(dataDir, legacyPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	snap := store.Snapshot()
	if got := snap["legacy_read.pdf"]; !got.IsRead || got.Page != 1 {
		t.Fatalf("legacy_read.pdf = %+v, want {IsRead:true Page:1}", got)
	}
	if _, exists := snap["legacy_unread.pdf"]; exists {
		t.Fatal("expected legacy_unread.pdf=false to be skipped on import")
	}
	if got := snap["tracked_open.pdf"]; got.IsRead || got.Page != 7 {
		t.Fatalf("tracked_open.pdf = %+v, want {IsRead:false Page:7}", got)
	}
	if got := snap["tracked_done.pdf"]; !got.IsRead || got.Page != 12 {
		t.Fatalf("tracked_done.pdf = %+v, want {IsRead:true Page:12}", got)
	}

	// Mutate new store and confirm legacy file is untouched.
	if err := store.SavePage("tracked_open.pdf", 9, true); err != nil {
		t.Fatalf("SavePage: %v", err)
	}
	if isRead, err := store.ToggleRead("legacy_read.pdf"); err != nil || isRead {
		t.Fatalf("ToggleRead = (%v, %v), want (false, nil)", isRead, err)
	}

	legacyAfter, err := os.ReadFile(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(legacyAfter) != legacyJSON {
		t.Fatal("legacy Python read_articles.json was modified")
	}

	// Reopening must use ToolData copy, not re-import legacy.
	store2, err := readstate.Open(dataDir, legacyPath)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	snap2 := store2.Snapshot()
	if got := snap2["tracked_open.pdf"]; !got.IsRead || got.Page != 9 {
		t.Fatalf("after restart tracked_open.pdf = %+v, want {IsRead:true Page:9}", got)
	}
	if got := snap2["legacy_read.pdf"]; got.IsRead {
		t.Fatalf("after restart legacy_read.pdf = %+v, want IsRead:false", got)
	}
}
