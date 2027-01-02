package library_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nav-shubham/icai-go/internal/library"
)

func setupTestLib(t *testing.T) (libDir, dataDir string, lib *library.Library) {
	t.Helper()
	libDir = t.TempDir()
	dataDir = t.TempDir()

	for _, rel := range []string{
		"students_journal",
		filepath.Join("members_journal", "parts"),
		"cs_journal",
		filepath.Join("expert_opinions_volumes", "parts"),
		"expert_opinions",
	} {
		if err := os.MkdirAll(filepath.Join(libDir, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	lib, err := library.Open(libDir, dataDir)
	if err != nil {
		t.Fatalf("library.Open: %v", err)
	}
	t.Cleanup(func() { _ = lib.Close() })
	return libDir, dataDir, lib
}

func TestExpertFallbackLookupOrder(t *testing.T) {
	libDir, _, lib := setupTestLib(t)
	volFile := filepath.Join(libDir, "expert_opinions_volumes", "parts", "shared.pdf")
	indFile := filepath.Join(libDir, "expert_opinions", "shared.pdf")
	onlyInd := filepath.Join(libDir, "expert_opinions", "individual.pdf")

	if err := os.WriteFile(volFile, []byte("%PDF-volume"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(indFile, []byte("%PDF-individual"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(onlyInd, []byte("%PDF-only-ind"), 0o644); err != nil {
		t.Fatal(err)
	}

	f, _, err := lib.OpenPDF("expert", "shared.pdf")
	if err != nil {
		t.Fatalf("OpenPDF shared: %v", err)
	}
	buf := make([]byte, 32)
	n, _ := f.Read(buf)
	_ = f.Close()
	if string(buf[:n]) != "%PDF-volume" {
		t.Fatalf("expected volumes/parts to take precedence, got %q", string(buf[:n]))
	}

	f2, _, err := lib.OpenPDF("expert", "individual.pdf")
	if err != nil {
		t.Fatalf("OpenPDF individual: %v", err)
	}
	n2, _ := f2.Read(buf)
	_ = f2.Close()
	if string(buf[:n2]) != "%PDF-only-ind" {
		t.Fatalf("expected fallback to expert_opinions, got %q", string(buf[:n2]))
	}
}

func TestOverwriteBackupAndRejectedSave(t *testing.T) {
	libDir, dataDir, lib := setupTestLib(t)
	origBytes := []byte("%PDF-1.7 original content\n%%EOF\n")
	target := filepath.Join(libDir, "students_journal", "sample.pdf")
	if err := os.WriteFile(target, origBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1a. Rejected invalid header leaves original untouched and creates no backup/temp file.
	err := lib.OverwritePDF("student", "sample.pdf", []byte("NOT A PDF\n%%EOF\n"))
	if !errors.Is(err, library.ErrInvalidPDF) {
		t.Fatalf("expected ErrInvalidPDF for bad header, got %v", err)
	}
	// 1b. Truncated PDF starting with %PDF but missing %%EOF is also rejected.
	err = lib.OverwritePDF("student", "sample.pdf", []byte("%PDF-1.7 truncated body"))
	if !errors.Is(err, library.ErrInvalidPDF) {
		t.Fatalf("expected ErrInvalidPDF for missing %%%%EOF, got %v", err)
	}
	got, _ := os.ReadFile(target)
	if !bytes.Equal(got, origBytes) {
		t.Fatalf("rejected save modified original: %q", got)
	}
	backupPath := filepath.Join(dataDir, "backups", "student", "sample.pdf")
	if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected save must not create a backup")
	}

	// 2. First valid overwrite with highlight annotation backs up original and replaces target.
	v2 := []byte("%PDF-1.7\n<< /Type /Annot /Subtype /Highlight /Contents (key note) >>\n%%EOF\n")
	if err := lib.OverwritePDF("student", "sample.pdf", v2); err != nil {
		t.Fatalf("first overwrite failed: %v", err)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, v2) || !bytes.Contains(got, []byte("/Subtype /Highlight")) {
		t.Fatalf("expected v2 with highlight in target, got %q", got)
	}
	if gotBak, _ := os.ReadFile(backupPath); !bytes.Equal(gotBak, origBytes) {
		t.Fatalf("expected original bytes in backup, got %q", gotBak)
	}

	// 3. Second valid overwrite keeps original backup intact.
	v3 := []byte("%PDF-1.7 annotated v3\n%%EOF\n")
	if err := lib.OverwritePDF("student", "sample.pdf", v3); err != nil {
		t.Fatalf("second overwrite failed: %v", err)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, v3) {
		t.Fatalf("expected v3 in target, got %q", got)
	}
	if gotBak, _ := os.ReadFile(backupPath); !bytes.Equal(gotBak, origBytes) {
		t.Fatalf("second overwrite replaced original backup: %q", gotBak)
	}

	// 4. Same filename in a different category gets its own isolated backup.
	memberOrig := []byte("%PDF-1.7 member original\n%%EOF\n")
	memberTarget := filepath.Join(libDir, "members_journal", "parts", "sample.pdf")
	if err := os.WriteFile(memberTarget, memberOrig, 0o644); err != nil {
		t.Fatal(err)
	}
	memberV2 := []byte("%PDF-1.7 member highlighted\n%%EOF\n")
	if err := lib.OverwritePDF("member", "sample.pdf", memberV2); err != nil {
		t.Fatalf("member overwrite failed: %v", err)
	}
	memberBak := filepath.Join(dataDir, "backups", "member", "sample.pdf")
	if gotBak, _ := os.ReadFile(memberBak); !bytes.Equal(gotBak, memberOrig) {
		t.Fatalf("expected member original backup, got %q", gotBak)
	}
	if gotBak, _ := os.ReadFile(backupPath); !bytes.Equal(gotBak, origBytes) {
		t.Fatalf("student backup was affected by member overwrite: %q", gotBak)
	}

	// 5. No leftover temp files in category folder.
	entries, err := os.ReadDir(filepath.Join(libDir, "students_journal"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("found leftover temp file %q", e.Name())
		}
	}
}

func TestTraversalAndSymlinkEscapeBlocked(t *testing.T) {
	libDir, _, lib := setupTestLib(t)
	outside := filepath.Join(libDir, "secret.pdf")
	if err := os.WriteFile(outside, []byte("%PDF-secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{"", ".", "..", "../secret.pdf", `..\secret.pdf`, "sub/file.pdf", "a\x00b.pdf"} {
		if _, _, err := lib.OpenPDF("student", bad); !errors.Is(err, library.ErrInvalidFilename) {
			t.Errorf("OpenPDF(%q) = %v, want ErrInvalidFilename", bad, err)
		}
		if err := lib.OverwritePDF("student", bad, []byte("%PDF-evil")); !errors.Is(err, library.ErrInvalidFilename) {
			t.Errorf("OverwritePDF(%q) = %v, want ErrInvalidFilename", bad, err)
		}
	}

	// Symlink pointing outside category root must be blocked by os.Root.
	if runtime.GOOS != "windows" {
		link := filepath.Join(libDir, "students_journal", "escape.pdf")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		if _, _, err := lib.OpenPDF("student", "escape.pdf"); err == nil {
			t.Fatal("expected symlink escape outside os.Root to fail")
		}
		if err := lib.OverwritePDF("student", "escape.pdf", []byte("%PDF-evil")); err == nil {
			t.Fatal("expected overwrite through escaping symlink to fail")
		}
	}
}
