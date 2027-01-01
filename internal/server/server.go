package server

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/nav-shubham/icai-go/internal/auth"
	"github.com/nav-shubham/icai-go/internal/index"
	"github.com/nav-shubham/icai-go/internal/library"
	"github.com/nav-shubham/icai-go/internal/readstate"
)

const (
	maxPDFUploadBytes = 200 << 20 // 200 MiB
	maxFormBytes      = 64 << 10  // 64 KiB
)

// Server serves the ICAI reader API, PDFs, PDF.js viewer, and UI assets.
type Server struct {
	auth      *auth.Manager
	index     *index.Store
	readState *readstate.Store
	lib       *library.Library
	uiFS      fs.FS
	pdfjsFS   fs.FS
}

// Options configures a Server instance.
type Options struct {
	Auth      *auth.Manager
	Index     *index.Store
	ReadState *readstate.Store
	Library   *library.Library
	UIFS      fs.FS
	PDFJSFS   fs.FS
}

// New constructs a Server.
func New(opts Options) *Server {
	return &Server{
		auth:      opts.Auth,
		index:     opts.Index,
		readState: opts.ReadState,
		lib:       opts.Library,
		uiFS:      opts.UIFS,
		pdfjsFS:   opts.PDFJSFS,
	}
}

// Handler returns the root http.Handler with standard-library routing.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")

		p := r.URL.Path

		switch {
		case p == "/api/login":
			s.handleLogin(w, r)
		case p == "/api/logout":
			s.handleLogout(w, r)
		case p == "/" || p == "/index.html":
			s.handleIndexHTML(w, r)
		case strings.HasPrefix(p, "/assets/"):
			s.handlePublicAsset(w, r, p)
		case p == "/api/index":
			s.requireAuth(w, r, s.handleIndex)
		case p == "/api/read_status":
			s.requireAuth(w, r, s.handleReadStatus)
		case p == "/api/mark_read":
			s.requireAuth(w, r, s.handleMarkRead)
		case p == "/api/toggle_read":
			s.requireAuth(w, r, s.handleToggleRead)
		case p == "/api/save_page":
			s.requireAuth(w, r, s.handleSavePage)
		case p == "/api/overwrite_pdf":
			s.requireAuthMsg(w, r, "Unauthorized", s.handleOverwritePDF)
		case strings.HasPrefix(p, "/pdf/"):
			s.requireAuth(w, r, s.handlePDF)
		case strings.HasPrefix(p, "/pdfjs/"):
			s.requireAuth(w, r, s.handlePDFJS)
		default:
			if !s.auth.IsAuthorized(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"success": false,
					"message": "Unauthorized. Please log in.",
				})
				return
			}
			http.NotFound(w, r)
		}
	})
}

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request, next http.HandlerFunc) {
	s.requireAuthMsg(w, r, "Unauthorized. Please log in.", next)
}

func (s *Server) requireAuthMsg(w http.ResponseWriter, r *http.Request, msg string, next http.HandlerFunc) {
	if !s.auth.IsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"success": false,
			"message": msg,
		})
		return
	}
	next(w, r)
}

func (s *Server) handleIndexHTML(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.uiFS == nil {
		http.Error(w, "UI assets not configured", http.StatusNotFound)
		return
	}

	target := "login.html"
	if s.auth.IsAuthorized(r) {
		target = "index.html"
	}
	data, err := fs.ReadFile(s.uiFS, target)
	if err != nil {
		// In the Svelte build, both states share index.html.
		if target == "login.html" {
			data, err = fs.ReadFile(s.uiFS, "index.html")
		}
		if err != nil {
			http.Error(w, target+" not found", http.StatusNotFound)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (s *Server) handlePublicAsset(w http.ResponseWriter, r *http.Request, urlPath string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.uiFS == nil {
		http.NotFound(w, r)
		return
	}
	rel := strings.TrimPrefix(path.Clean(urlPath), "/")
	if rel == "" || strings.HasPrefix(rel, "..") {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	serveFSFile(w, r, s.uiFS, rel)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Invalid login request",
		})
		return
	}
	username := r.PostFormValue("username")
	password := r.PostFormValue("password")
	if !s.auth.CheckCredentials(username, password) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"success": false,
			"message": "Invalid username or password",
		})
		return
	}
	if err := s.auth.SetSessionCookie(w); err != nil {
		slog.Error("failed to set session cookie", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Failed to create session",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	auth.ClearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	snap, err := s.index.Get()
	if err != nil {
		if errors.Is(err, index.ErrNotFound) {
			http.Error(w, "Index not found", http.StatusNotFound)
			return
		}
		slog.Error("failed to load index", "error", err)
		http.Error(w, "Failed to load index", http.StatusInternalServerError)
		return
	}

	w.Header().Set("ETag", snap.ETag)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Vary", "Accept-Encoding")
	if etagMatches(r.Header.Get("If-None-Match"), snap.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(snap.Gzipped)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(snap.Gzipped)
		}
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(snap.Raw)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(snap.Raw)
	}
}

func (s *Server) handleReadStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.readState.Snapshot())
}

func (s *Server) handleMarkRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	filename := r.URL.Query().Get("filename")
	if filename == "" {
		http.Error(w, "Missing filename", http.StatusBadRequest)
		return
	}
	if err := s.readState.MarkRead(filename); err != nil {
		slog.Error("mark_read failed", "filename", filename, "error", err)
		http.Error(w, "Failed to update read status", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleToggleRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	filename := r.URL.Query().Get("filename")
	if filename == "" {
		http.Error(w, "Missing filename", http.StatusBadRequest)
		return
	}
	isRead, err := s.readState.ToggleRead(filename)
	if err != nil {
		slog.Error("toggle_read failed", "filename", filename, "error", err)
		http.Error(w, "Failed to update read status", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "isRead": isRead})
}

func (s *Server) handleSavePage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	filename := q.Get("filename")
	pageStr := q.Get("page")
	if filename == "" || pageStr == "" {
		http.Error(w, "Missing filename or page", http.StatusBadRequest)
		return
	}
	page, err := strconv.Atoi(pageStr)
	if err != nil || page <= 0 {
		http.Error(w, "Invalid page number", http.StatusBadRequest)
		return
	}
	isRead := strings.EqualFold(q.Get("is_read"), "true")
	if err := s.readState.SavePage(filename, page, isRead); err != nil {
		slog.Error("save_page failed", "filename", filename, "page", page, "error", err)
		http.Error(w, "Failed to save page", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	rawEscaped := strings.TrimPrefix(r.URL.EscapedPath(), "/pdf/")
	categoryEsc, filenameEsc, ok := strings.Cut(rawEscaped, "/")
	if !ok || categoryEsc == "" || filenameEsc == "" || strings.Contains(filenameEsc, "/") {
		http.Error(w, "Invalid PDF path", http.StatusBadRequest)
		return
	}

	category, err := url.PathUnescape(categoryEsc)
	if err != nil {
		http.Error(w, "Invalid PDF path", http.StatusBadRequest)
		return
	}
	filename, err := url.PathUnescape(filenameEsc)
	if err != nil {
		http.Error(w, "Invalid PDF path", http.StatusBadRequest)
		return
	}

	f, info, err := s.lib.OpenPDF(category, filename)
	if err != nil {
		switch {
		case errors.Is(err, library.ErrInvalidCategory):
			http.Error(w, "Category not found", http.StatusNotFound)
		case errors.Is(err, library.ErrInvalidFilename):
			http.Error(w, "Invalid filename", http.StatusBadRequest)
		case errors.Is(err, library.ErrNotFound):
			http.Error(w, "File not found: "+filename, http.StatusNotFound)
		default:
			slog.Error("open PDF failed", "category", category, "filename", filename, "error", err)
			http.Error(w, "Failed to open file", http.StatusInternalServerError)
		}
		return
	}
	defer f.Close()

	etag := library.ComputeETag(info)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("ETag", etag)
	if disp := mime.FormatMediaType("inline", map[string]string{"filename": filename}); disp != "" {
		w.Header().Set("Content-Disposition", disp)
	}
	http.ServeContent(w, r, filename, info.ModTime(), f)
}

func (s *Server) handleOverwritePDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	category := q.Get("category")
	filename := q.Get("filename")
	if category == "" || filename == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Missing category or filename",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxPDFUploadBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
				"success": false,
				"message": "PDF payload too large",
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Failed to read request body",
		})
		return
	}

	if err := s.lib.OverwritePDF(category, filename, data); err != nil {
		switch {
		case errors.Is(err, library.ErrInvalidCategory):
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid category"})
		case errors.Is(err, library.ErrInvalidFilename):
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid filename"})
		case errors.Is(err, library.ErrInvalidPDF):
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid PDF bytes received"})
		case errors.Is(err, library.ErrNotFound):
			writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "File not found"})
		default:
			slog.Error("overwrite PDF failed", "category", category, "filename", filename, "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"success": false,
				"message": "Error writing file: " + err.Error(),
			})
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handlePDFJS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.pdfjsFS == nil {
		http.NotFound(w, r)
		return
	}
	raw := strings.TrimPrefix(r.URL.EscapedPath(), "/pdfjs/")
	unescaped, err := url.PathUnescape(raw)
	if err != nil || strings.ContainsRune(unescaped, 0) || strings.Contains(unescaped, `\`) {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	for _, seg := range strings.Split(unescaped, "/") {
		if seg == ".." {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
	}
	rel := strings.TrimPrefix(path.Clean("/"+unescaped), "/")
	if rel == "" || strings.HasPrefix(rel, "..") {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	serveFSFile(w, r, s.pdfjsFS, rel)
}

func serveFSFile(w http.ResponseWriter, r *http.Request, fsys fs.FS, rel string) {
	f, err := fsys.Open(rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	if ct := contentTypeForExt(path.Ext(rel)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, path.Base(rel), info.ModTime(), rs)
		return
	}
	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "Failed to read file", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func contentTypeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".wasm":
		return "application/wasm"
	case ".json":
		return "application/json"
	case ".properties":
		return "text/plain; charset=utf-8"
	case ".bcmap":
		return "application/octet-stream"
	default:
		if ct := mime.TypeByExtension(ext); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		if strings.Contains(strings.ToLower(params), "q=0") && !strings.Contains(strings.ToLower(params), "q=0.") {
			return false
		}
		return true
	}
	return false
}

func etagMatches(header, etag string) bool {
	if header == "" || etag == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		c := strings.TrimSpace(candidate)
		if c == "*" || c == etag || strings.TrimPrefix(c, "W/") == etag {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
