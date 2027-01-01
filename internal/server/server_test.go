package server_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nav-shubham/icai-go/internal/auth"
	"github.com/nav-shubham/icai-go/internal/index"
	"github.com/nav-shubham/icai-go/internal/library"
	"github.com/nav-shubham/icai-go/internal/readstate"
	"github.com/nav-shubham/icai-go/internal/server"
)

type testEnv struct {
	handler    http.Handler
	libDir     string
	dataDir    string
	samplePDF  string
	sampleData []byte
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	libDir := t.TempDir()
	dataDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(libDir, "students_journal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(libDir, "scratch"), 0o755); err != nil {
		t.Fatal(err)
	}

	sampleData := []byte("%PDF-1.7\n0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ\n%%EOF\n")
	samplePDF := filepath.Join(libDir, "students_journal", "ICAI_Student_Journal_2026_05.pdf")
	if err := os.WriteFile(samplePDF, sampleData, 0o644); err != nil {
		t.Fatal(err)
	}

	indexJSON := []byte(`{"student":[{"filename":"ICAI_Student_Journal_2026_05.pdf","year":"2026","month":"05","page":1,"title":"May 2026","category":"student"}],"member":[],"expert":[],"cs_member":[]}`)
	indexPath := filepath.Join(libDir, "scratch", "journal_index.json")
	if err := os.WriteFile(indexPath, indexJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	legacyReadPath := filepath.Join(libDir, "scratch", "read_articles.json")
	if err := os.WriteFile(legacyReadPath, []byte(`{"legacy.pdf": true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	authMgr, err := auth.NewManager(dataDir, "alice", "s3cr3t", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	readStore, err := readstate.Open(dataDir, legacyReadPath)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(libDir, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lib.Close() })

	uiFS := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>INDEX</body></html>")},
		"login.html": {Data: []byte("<html><body>LOGIN</body></html>")},
	}
	pdfjsFS := fstest.MapFS{
		"web/viewer.html": {Data: []byte("<html>viewer</html>")},
	}

	srv := server.New(server.Options{
		Auth:      authMgr,
		Index:     index.NewStore(indexPath),
		ReadState: readStore,
		Library:   lib,
		UIFS:      uiFS,
		PDFJSFS:   pdfjsFS,
	})

	return &testEnv{
		handler:    srv.Handler(),
		libDir:     libDir,
		dataDir:    dataDir,
		samplePDF:  samplePDF,
		sampleData: sampleData,
	}
}

func (e *testEnv) login(t *testing.T) *http.Cookie {
	t.Helper()
	form := url.Values{"username": {"alice"}, "password": {"s3cr3t"}}
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	e.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("login failed: status=%d body=%s", rr.Code, rr.Body.String())
	}
	cookies := rr.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("login did not set session cookie")
	}
	c := cookies[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected cookie attributes: HttpOnly=%v SameSite=%v", c.HttpOnly, c.SameSite)
	}
	return c
}

func TestAuthGateLoginLogoutAndIndexGzip(t *testing.T) {
	env := newTestEnv(t)

	// Unauthenticated root serves login.html.
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "LOGIN") {
		t.Fatalf("expected LOGIN page, got %d %q", rr.Code, rr.Body.String())
	}

	// Unauthenticated API returns 401.
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/index", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/index, got %d", rr.Code)
	}

	// Bad login returns 401.
	badForm := url.Values{"username": {"alice"}, "password": {"wrong"}}
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(badForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad login, got %d", rr.Code)
	}

	cookie := env.login(t)

	// Authenticated root serves index.html.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "INDEX") {
		t.Fatalf("expected INDEX page, got %d %q", rr.Code, rr.Body.String())
	}

	// Gzipped /api/index + ETag 304.
	req = httptest.NewRequest(http.MethodGet, "/api/index", nil)
	req.AddCookie(cookie)
	req.Header.Set("Accept-Encoding", "gzip")
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("/api/index status = %d", rr.Code)
	}
	if rr.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip, got %q", rr.Header().Get("Content-Encoding"))
	}
	etag := rr.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header on /api/index")
	}
	gr, err := gzip.NewReader(bytes.NewReader(rr.Body.Bytes()))
	if err != nil {
		t.Fatalf("invalid gzip body: %v", err)
	}
	raw, _ := io.ReadAll(gr)
	_ = gr.Close()
	if !strings.Contains(string(raw), "ICAI_Student_Journal_2026_05.pdf") {
		t.Fatalf("unexpected unzipped index: %s", raw)
	}

	// If-None-Match returns 304.
	req = httptest.NewRequest(http.MethodGet, "/api/index", nil)
	req.AddCookie(cookie)
	req.Header.Set("If-None-Match", etag)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rr.Code)
	}

	// Logout clears cookie.
	req = httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("logout status = %d", rr.Code)
	}
	if cookies := rr.Result().Cookies(); len(cookies) == 0 || cookies[0].MaxAge >= 0 {
		t.Fatalf("expected logout to clear cookie, got %+v", cookies)
	}
}

func TestPDFRangeRequestsAndTraversalRejected(t *testing.T) {
	env := newTestEnv(t)
	cookie := env.login(t)

	// Range request returns 206 Partial Content.
	req := httptest.NewRequest(http.MethodGet, "/pdf/student/ICAI_Student_Journal_2026_05.pdf", nil)
	req.AddCookie(cookie)
	req.Header.Set("Range", "bytes=0-7")
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d (%s)", rr.Code, rr.Body.String())
	}
	if got := rr.Body.String(); got != "%PDF-1.7" {
		t.Fatalf("got range body %q, want %q", got, "%PDF-1.7")
	}
	if rr.Header().Get("ETag") == "" {
		t.Fatal("expected ETag header on PDF response")
	}

	// Traversal attempts must fail.
	traversalPaths := []string{
		"/pdf/student/..%2F..%2Fetc%2Fpasswd",
		"/pdf/student/%2e%2e%2fscratch%2fjournal_index.json",
		"/pdf/student/..%5Cscratch%5Cjournal_index.json",
		"/pdf/student/sub/file.pdf",
	}
	for _, p := range traversalPaths {
		req = httptest.NewRequest(http.MethodGet, p, nil)
		req.AddCookie(cookie)
		rr = httptest.NewRecorder()
		env.handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", p, rr.Code)
		}
	}

	// Overwrite traversal must fail.
	req = httptest.NewRequest(http.MethodPost, "/api/overwrite_pdf?category=student&filename=../evil.pdf", bytes.NewReader([]byte("%PDF-evil")))
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST overwrite traversal = %d, want 400", rr.Code)
	}
}

func TestOverwritePDFRejectedLeavesOriginalUntouched(t *testing.T) {
	env := newTestEnv(t)
	cookie := env.login(t)

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/overwrite_pdf?category=student&filename=ICAI_Student_Journal_2026_05.pdf",
		bytes.NewReader([]byte("not a valid pdf")),
	)
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid PDF bytes, got %d", rr.Code)
	}

	after, err := os.ReadFile(env.samplePDF)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, env.sampleData) {
		t.Fatal("original PDF was altered after rejected save")
	}

	// Verify read_status returns imported legacy entry.
	req = httptest.NewRequest(http.MethodGet, "/api/read_status", nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("read_status = %d", rr.Code)
	}
	var rs map[string]readstate.Entry
	if err := json.Unmarshal(rr.Body.Bytes(), &rs); err != nil {
		t.Fatal(err)
	}
	if !rs["legacy.pdf"].IsRead {
		t.Fatalf("expected legacy.pdf to be imported as read, got %+v", rs)
	}
}
