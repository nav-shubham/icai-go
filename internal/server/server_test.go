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
	"github.com/nav-shubham/icai-go/internal/userdata"
)

type testEnv struct {
	handler    http.Handler
	libDir     string
	dataDir    string
	indexPath  string
	legacyPath string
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

	env := &testEnv{
		libDir:     libDir,
		dataDir:    dataDir,
		indexPath:  indexPath,
		legacyPath: legacyReadPath,
		samplePDF:  samplePDF,
		sampleData: sampleData,
	}
	env.handler = buildHandler(t, libDir, dataDir, indexPath, legacyReadPath)
	return env
}

func buildHandler(t *testing.T, libDir, dataDir, indexPath, legacyReadPath string) http.Handler {
	t.Helper()
	authMgr, err := auth.NewManager(dataDir, "alice", "s3cr3t", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	readStore, err := readstate.Open(dataDir, legacyReadPath)
	if err != nil {
		t.Fatal(err)
	}
	userStore, err := userdata.Open(dataDir)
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
		"web/viewer.html":    {Data: []byte("<html>viewer</html>")},
		"web/viewer.mjs":     {Data: []byte("export {};")},
		"build/pdf.js":       {Data: []byte("console.log(1);")},
		"wasm/openjpeg.wasm": {Data: []byte{0x00, 0x61, 0x73, 0x6d}},
	}

	srv := server.New(server.Options{
		Auth:      authMgr,
		Index:     index.NewStore(indexPath),
		ReadState: readStore,
		UserData:  userStore,
		Library:   lib,
		UIFS:      uiFS,
		PDFJSFS:   pdfjsFS,
	})
	return srv.Handler()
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
	if c.Name != auth.CookieName || c.Name == "session_token" {
		t.Fatalf("unexpected cookie name %q (must differ from legacy session_token)", c.Name)
	}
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

func TestCrossOriginProtectionBlocksStateChanges(t *testing.T) {
	env := newTestEnv(t)
	cookie := env.login(t)

	// Cross-origin POST blocked by http.CrossOriginProtection.
	req := httptest.NewRequest(http.MethodPost, "/api/study/read", strings.NewReader(`{"category":"student","filename":"ICAI_Student_Journal_2026_05.pdf","isRead":true}`))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site POST, got %d", rr.Code)
	}

	// Cross-origin Origin mismatch on PUT blocked.
	req = httptest.NewRequest(http.MethodPut, "/api/study/meta", strings.NewReader(`{}`))
	req.AddCookie(cookie)
	req.Host = "127.0.0.1:8000"
	req.Header.Set("Origin", "https://evil.example")
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign Origin PUT, got %d", rr.Code)
	}

	// Cross-origin legacy GET mutation blocked.
	req = httptest.NewRequest(http.MethodGet, "/api/mark_read?filename=ICAI_Student_Journal_2026_05.pdf", nil)
	req.AddCookie(cookie)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site legacy GET mutation, got %d", rr.Code)
	}
}

func TestExplicitMIMEAndIndexReloadFallback(t *testing.T) {
	env := newTestEnv(t)
	cookie := env.login(t)

	cases := map[string]string{
		"/pdfjs/build/pdf.js":       "application/javascript",
		"/pdfjs/web/viewer.mjs":     "application/javascript",
		"/pdfjs/wasm/openjpeg.wasm": "application/wasm",
	}
	for p, wantPrefix := range cases {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		env.handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", p, rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, wantPrefix) {
			t.Errorf("GET %s Content-Type = %q, want prefix %q", p, ct, wantPrefix)
		}
	}

	// Warm index cache.
	req := httptest.NewRequest(http.MethodGet, "/api/index", nil)
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("initial /api/index = %d", rr.Code)
	}

	// Corrupt journal_index.json (simulating partial write by Python script).
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(env.indexPath, []byte(`{"student":[partial`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(env.indexPath, future, future)

	req = httptest.NewRequest(http.MethodGet, "/api/index", nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ICAI_Student_Journal_2026_05.pdf") {
		t.Fatalf("expected last good index to remain served, got %d %q", rr.Code, rr.Body.String())
	}
}

func TestPDFRangeRequestsAndTraversalRejected(t *testing.T) {
	env := newTestEnv(t)
	cookie := env.login(t)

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

	req = httptest.NewRequest(http.MethodPost, "/api/overwrite_pdf?category=student&filename=../evil.pdf", bytes.NewReader([]byte("%PDF-evil\n%%EOF\n")))
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST overwrite traversal = %d, want 400", rr.Code)
	}
}

func TestOverwritePDFValidationAndHighlightPersistence(t *testing.T) {
	env := newTestEnv(t)
	cookie := env.login(t)

	// Missing %%EOF rejected.
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/overwrite_pdf?category=student&filename=ICAI_Student_Journal_2026_05.pdf",
		bytes.NewReader([]byte("%PDF-1.7 truncated without eof")),
	)
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing EOF marker, got %d", rr.Code)
	}

	// Content-Length mismatch rejected.
	req = httptest.NewRequest(
		http.MethodPost,
		"/api/overwrite_pdf?category=student&filename=ICAI_Student_Journal_2026_05.pdf",
		bytes.NewReader([]byte("%PDF-1.7\n%%EOF\n")),
	)
	req.ContentLength = 999
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for Content-Length mismatch, got %d", rr.Code)
	}

	// Unknown Content-Length rejected with 411.
	req = httptest.NewRequest(
		http.MethodPost,
		"/api/overwrite_pdf?category=student&filename=ICAI_Student_Journal_2026_05.pdf",
		io.NopCloser(bytes.NewReader([]byte("%PDF-1.7\n%%EOF\n"))),
	)
	req.ContentLength = -1
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusLengthRequired {
		t.Fatalf("expected 411 for missing Content-Length, got %d", rr.Code)
	}

	after, _ := os.ReadFile(env.samplePDF)
	if !bytes.Equal(after, env.sampleData) {
		t.Fatal("original PDF was altered after rejected saves")
	}

	// Valid highlight PDF save persists and can be reopened via /pdf/.
	highlighted := []byte("%PDF-1.7\n<< /Type /Annot /Subtype /Highlight /C [1 1 0] >>\n%%EOF\n")
	req = httptest.NewRequest(
		http.MethodPost,
		"/api/overwrite_pdf?category=student&filename=ICAI_Student_Journal_2026_05.pdf",
		bytes.NewReader(highlighted),
	)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("valid overwrite failed: %d %s", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/pdf/student/ICAI_Student_Journal_2026_05.pdf", nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !bytes.Equal(rr.Body.Bytes(), highlighted) {
		t.Fatalf("reopened PDF did not preserve highlights: %d %q", rr.Code, rr.Body.String())
	}
}

func TestStudyDataSurvivesRestartAndIndexReload(t *testing.T) {
	env := newTestEnv(t)
	cookie := env.login(t)

	// Save bookmark, tag, note.
	metaBody := `{"category":"student","filename":"ICAI_Student_Journal_2026_05.pdf","bookmarked":true,"pageBookmarks":[{"page":2,"label":"Summary"}],"tags":["audit","ind-as"],"notes":"Important update"}`
	req := httptest.NewRequest(http.MethodPut, "/api/study/meta", strings.NewReader(metaBody))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT /api/study/meta = %d %s", rr.Code, rr.Body.String())
	}

	// Mark read with explicit date.
	req = httptest.NewRequest(http.MethodPost, "/api/study/read", strings.NewReader(`{"category":"student","filename":"ICAI_Student_Journal_2026_05.pdf","isRead":true,"page":5}`))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/study/read = %d %s", rr.Code, rr.Body.String())
	}

	// Save reading list & tabs.
	req = httptest.NewRequest(http.MethodPut, "/api/study/reading_list", strings.NewReader(`{"items":[{"category":"student","filename":"ICAI_Student_Journal_2026_05.pdf"}]}`))
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT /api/study/reading_list = %d %s", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest(http.MethodPut, "/api/study/tabs", strings.NewReader(`{"tabs":[{"category":"student","filename":"ICAI_Student_Journal_2026_05.pdf","page":5}],"activeTab":{"category":"student","filename":"ICAI_Student_Journal_2026_05.pdf"}}`))
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT /api/study/tabs = %d %s", rr.Code, rr.Body.String())
	}

	// Reload index with a new entry AND restart server against same dataDir.
	newIdx := []byte(`{"student":[{"filename":"ICAI_Student_Journal_2026_05.pdf","year":"2026","month":"05","page":1,"title":"May 2026 Updated","category":"student"},{"filename":"ICAI_Student_Journal_2026_06.pdf","year":"2026","month":"06","page":1,"title":"June 2026","category":"student"}],"member":[],"expert":[],"cs_member":[]}`)
	if err := os.WriteFile(env.indexPath, newIdx, 0o644); err != nil {
		t.Fatal(err)
	}
	restarted := buildHandler(t, env.libDir, env.dataDir, env.indexPath, env.legacyPath)

	req = httptest.NewRequest(http.MethodGet, "/api/study", nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	restarted.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/study after restart = %d", rr.Code)
	}
	var st userdata.State
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	meta := st.Articles["student/ICAI_Student_Journal_2026_05.pdf"]
	if !meta.Bookmarked || meta.Notes != "Important update" || meta.ReadAt == "" || len(meta.Tags) != 2 {
		t.Fatalf("study metadata lost after restart: %+v", meta)
	}
	if len(st.ReadingList) != 1 || len(st.OpenTabs) != 1 || st.OpenTabs[0].Page != 5 {
		t.Fatalf("reading list / tabs lost after restart: %+v", st)
	}

	// Legacy imported read item remains read with NO invented readAt date.
	req = httptest.NewRequest(http.MethodGet, "/api/read_status", nil)
	req.AddCookie(cookie)
	rr = httptest.NewRecorder()
	restarted.ServeHTTP(rr, req)
	var rs map[string]readstate.Entry
	if err := json.Unmarshal(rr.Body.Bytes(), &rs); err != nil {
		t.Fatal(err)
	}
	if !rs["legacy.pdf"].IsRead {
		t.Fatalf("expected legacy.pdf to remain read, got %+v", rs)
	}
	for k, v := range st.Articles {
		if strings.Contains(k, "legacy.pdf") && v.ReadAt != "" {
			t.Fatalf("must not invent readAt for imported legacy.pdf, got %+v", v)
		}
	}
}
