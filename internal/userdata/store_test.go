package userdata_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nav-shubham/icai-go/internal/userdata"
)

func TestStudyDataPersistsAcrossRestartAndCreatesDatedBackups(t *testing.T) {
	dataDir := t.TempDir()
	day1 := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)

	s1, err := userdata.Open(dataDir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	s1.SetClock(func() time.Time { return day1 })

	key, meta, err := s1.UpdateMeta(
		"member",
		"ICAI_Member_Journal_2026_05_1369_Cover.pdf",
		true,
		[]userdata.PageBookmark{{Page: 3, Label: "Key section"}},
		[]string{"Ind-AS", "Tax", "tax"},
		"Check paragraph 4.2",
	)
	if err != nil {
		t.Fatalf("UpdateMeta: %v", err)
	}
	if key != "member/ICAI_Member_Journal_2026_05_1369_Cover.pdf" {
		t.Fatalf("unexpected key: %q", key)
	}
	if len(meta.Tags) != 2 || meta.Tags[0] != "ind-as" || meta.Tags[1] != "tax" {
		t.Fatalf("expected normalized deduped tags, got %+v", meta.Tags)
	}

	if _, err := s1.SetReadingList([]userdata.ItemRef{
		{Category: "member", Filename: "ICAI_Member_Journal_2026_05_1369_Cover.pdf"},
		{Category: "expert", Filename: "EAC_Opinion_Opinion_1.pdf"},
	}); err != nil {
		t.Fatalf("SetReadingList: %v", err)
	}
	if err := s1.SetTabs([]userdata.OpenTab{
		{Category: "expert", Filename: "EAC_Opinion_Opinion_1.pdf", Page: 4},
	}, &userdata.ItemRef{Category: "expert", Filename: "EAC_Opinion_Opinion_1.pdf"}); err != nil {
		t.Fatalf("SetTabs: %v", err)
	}

	// Next day update creates a dated backup of the previous day's file.
	s1.SetClock(func() time.Time { return day2 })
	readAt, err := s1.SetReadAt("member", "ICAI_Member_Journal_2026_05_1369_Cover.pdf", true)
	if err != nil || readAt == "" {
		t.Fatalf("SetReadAt = (%q, %v), want non-empty timestamp", readAt, err)
	}

	backupPath := filepath.Join(dataDir, "backups", "state", "study_data-2027-01-03.json")
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("expected dated backup at %s: %v", backupPath, err)
	}

	// Reopen (simulate restart) and verify everything survived intact.
	s2, err := userdata.Open(dataDir)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	snap := s2.Snapshot()
	gotMeta := snap.Articles[key]
	if !gotMeta.Bookmarked || len(gotMeta.PageBookmarks) != 1 || gotMeta.PageBookmarks[0].Page != 3 {
		t.Fatalf("bookmarks lost on restart: %+v", gotMeta)
	}
	if gotMeta.Notes != "Check paragraph 4.2" || gotMeta.ReadAt != readAt {
		t.Fatalf("notes/readAt lost on restart: %+v", gotMeta)
	}
	if len(snap.ReadingList) != 2 || snap.ReadingList[1].Filename != "EAC_Opinion_Opinion_1.pdf" {
		t.Fatalf("reading list lost on restart: %+v", snap.ReadingList)
	}
	if len(snap.OpenTabs) != 1 || snap.OpenTabs[0].Page != 4 || snap.ActiveTab == nil {
		t.Fatalf("open tabs lost on restart: %+v", snap)
	}

	// Reject invalid category / traversal paths.
	for _, bad := range [][2]string{
		{"unknown", "file.pdf"},
		{"student", "../secret.pdf"},
		{"student", `sub\file.pdf`},
		{"student", "/abs.pdf"},
		{"student", ""},
	} {
		if _, _, err := userdata.ArticleKey(bad[0], bad[1]); !errors.Is(err, userdata.ErrInvalidKey) {
			t.Errorf("ArticleKey(%q, %q) = %v, want ErrInvalidKey", bad[0], bad[1], err)
		}
	}
}
