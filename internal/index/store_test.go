package index_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nav-shubham/icai-go/internal/index"
)

func TestIndexReloadsOnChangeAndCompresses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal_index.json")

	v1 := []byte(`{"student":[{"filename":"a.pdf"}],"member":[],"expert":[],"cs_member":[]}`)
	if err := os.WriteFile(path, v1, 0o600); err != nil {
		t.Fatal(err)
	}

	store := index.NewStore(path)
	s1, err := store.Get()
	if err != nil {
		t.Fatalf("Get v1: %v", err)
	}
	if !bytes.Equal(s1.Raw, v1) {
		t.Fatalf("unexpected v1 raw bytes: %s", s1.Raw)
	}

	gr, err := gzip.NewReader(bytes.NewReader(s1.Gzipped))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	unzipped, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || !bytes.Equal(unzipped, v1) {
		t.Fatalf("gzipped round-trip mismatch: %v / %s", err, unzipped)
	}

	// Ensure mtime/size changes trigger reload.
	v2 := []byte(`{"student":[{"filename":"a.pdf"},{"filename":"b.pdf"}],"member":[],"expert":[],"cs_member":[]}`)
	if err := os.WriteFile(path, v2, 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, future, future)

	s2, err := store.Get()
	if err != nil {
		t.Fatalf("Get v2: %v", err)
	}
	if !bytes.Equal(s2.Raw, v2) {
		t.Fatalf("expected reload with v2, got %s", s2.Raw)
	}
	if s2.ETag == s1.ETag {
		t.Fatal("expected ETag to change after reload")
	}
}
