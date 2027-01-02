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
	"github.com/nav-shubham/icai-go/internal/userdata"
)

const (
	// Largest library PDF is ~230.8 MiB (242,039,761 bytes); leave ample headroom
	// for highlight annotations added inside PDF.js.
	maxPDFUploadBytes = 350 << 20 // 350 MiB
	maxFormBytes      = 64 << 10  // 64 KiB
	maxJSONBytes      = 4 << 20   // 4 MiB
)

// Server serves the ICAI reader API, PDFs, PDF.js viewer, and UI assets.
type Server struct {
	auth      *auth.Manager
	index     *index.Store
	readState *readstate.Store
	userData  *userdata.Store
	lib       *library.Library
	uiFS      fs.FS
	pdfjsFS   fs.FS
	csrf      *http.CrossOriginProtection
}

// Options configures a Server instance.
type Options struct {
	Auth      *auth.Manager
	Index     *index.Store
	ReadState *readstate.Store
	UserData  *userdata.Store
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
		userData:  opts.UserData,
		lib:       opts.Library,
		uiFS:      opts.UIFS,
		pdfjsFS:   opts.PDFJSFS,
		csrf:      http.NewCrossOriginProtection(),
	}
}

// Handler returns the root http.Handler with standard-library routing and
// cross-origin protection on state-changing routes.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")

		p := r.URL.Path

		switch {
		case p == "/api/login":
			s.protectUnsafe(w, r, s.handleLogin)
		case p == "/api/logout":
			s.protectUnsafe(w, r, s.handleLogout)
		case p == "/" || p == "/index.html":
			s.handleIndexHTML(w, r)
		case strings.HasPrefix(p, "/assets/"):
			s.handlePublicAsset(w, r, p)
		case p == "/api/index":
			s.requireAuth(w, r, s.handleIndex)
		case p == "/api/read_status":
			s.requireAuth(w, r, s.handleReadStatus)
		case p == "/api/mark_read":
			s.requireAuth(w, r, s.protectLegacyGET(s.handleMarkRead))
		case p == "/api/toggle_read":
			s.requireAuth(w, r, s.protectLegacyGET(s.handleToggleRead))
		case p == "/api/save_page":
			s.requireAuth(w, r, s.protectLegacyGET(s.handleSavePage))
		case p == "/api/overwrite_pdf":
			s.requireAuthMsg(w, r, "Unauthorized", func(w http.ResponseWriter, r *http.Request) {
				s.protectUnsafe(w, r, s.handleOverwritePDF)
			})
		case p == "/api/study":
			s.requireAuth(w, r, s.handleStudyGet)
		case p == "/api/study/meta":
			s.requireAuth(w, r, func(w http.ResponseWriter, r *http.Request) {
				s.protectUnsafe(w, r, s.handleStudyMeta)
			})
		case p == "/api/study/read":
			s.requireAuth(w, r, func(w http.ResponseWriter, r *http.Request) {
				s.protectUnsafe(w, r, s.handleStudyRead)
			})
		case p == "/api/study/reading_list":
			s.requireAuth(w, r, func(w http.ResponseWriter, r *http.Request) {
				s.protectUnsafe(w, r, s.handleStudyReadingList)
			})
		case p == "/api/study/tabs":
			s.requireAuth(w, r, func(w http.ResponseWriter, r *http.Request) {
				s.protectUnsafe(w, r, s.handleStudyTabs)
			})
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

func (s *Server) protectUnsafe(w http.ResponseWriter, r *http.Request, next http.HandlerFunc) {
	if err := s.csrf.Check(r); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"success": false,
			"message": "Cross-origin request rejected",
		})
		return
	}
	next(w, r)
}

// protectLegacyGET enforces cross-origin checks on legacy state-changing GET routes
// because http.CrossOriginProtection allows safe methods by default.
func (s *Server) protectLegacyGET(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs == "cross-site" {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"success": false,
				"message": "Cross-origin request rejected",
			})
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if u, err := url.Parse(origin); err != nil || !strings.EqualFold(u.Host, r.Host) {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"success": false,
					"message": "Cross-origin request rejected",
				})
				return
			}
		}
		next(w, r)
	}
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
	q := r.URL.Query()
	filename := q.Get("filename")
	if filename == "" {
		http.Error(w, "Missing filename", http.StatusBadRequest)
		return
	}
	if err := s.readState.MarkRead(filename); err != nil {
		slog.Error("mark_read failed", "filename", filename, "error", err)
		http.Error(w, "Failed to update read status", http.StatusInternalServerError)
		return
	}
	if cat := q.Get("category"); cat != "" && s.userData != nil {
		if _, err := s.userData.SetReadAt(cat, filename, true); err != nil {
			slog.Warn("record readAt failed", "category", cat, "filename", filename, "error", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleToggleRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	filename := q.Get("filename")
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
	if cat := q.Get("category"); cat != "" && s.userData != nil {
		if _, err := s.userData.SetReadAt(cat, filename, isRead); err != nil {
			slog.Warn("record readAt failed", "category", cat, "filename", filename, "error", err)
		}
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
	prevRead := s.readState.Snapshot()[filename].IsRead
	if err := s.readState.SavePage(filename, page, isRead); err != nil {
		slog.Error("save_page failed", "filename", filename, "page", page, "error", err)
		http.Error(w, "Failed to save page", http.StatusInternalServerError)
		return
	}
	if isRead && !prevRead && s.userData != nil {
		if cat := q.Get("category"); cat != "" {
			if _, err := s.userData.SetReadAt(cat, filename, true); err != nil {
				slog.Warn("record readAt failed", "category", cat, "filename", filename, "error", err)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleStudyGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.userData == nil {
		writeJSON(w, http.StatusOK, userdata.State{
			Articles:    map[string]userdata.ArticleMeta{},
			ReadingList: []userdata.ItemRef{},
			OpenTabs:    []userdata.OpenTab{},
		})
		return
	}
	writeJSON(w, http.StatusOK, s.userData.Snapshot())
}

func (s *Server) handleStudyMeta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.userData == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "message": "Study store not configured"})
		return
	}
	var req struct {
		Category      string                  `json:"category"`
		Filename      string                  `json:"filename"`
		Bookmarked    bool                    `json:"bookmarked"`
		PageBookmarks []userdata.PageBookmark `json:"pageBookmarks"`
		Tags          []string                `json:"tags"`
		Notes         string                  `json:"notes"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid JSON body"})
		return
	}
	key, meta, err := s.userData.UpdateMeta(req.Category, req.Filename, req.Bookmarked, req.PageBookmarks, req.Tags, req.Notes)
	if err != nil {
		if errors.Is(err, userdata.ErrInvalidKey) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
			return
		}
		slog.Error("study meta update failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to save metadata"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "key": key, "meta": meta})
}

func (s *Server) handleStudyRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Category string `json:"category"`
		Filename string `json:"filename"`
		IsRead   bool   `json:"isRead"`
		Page     int    `json:"page"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid JSON body"})
		return
	}
	if _, _, err := userdata.ArticleKey(req.Category, req.Filename); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
		return
	}
	page := req.Page
	if page <= 0 {
		existing := s.readState.Snapshot()[req.Filename]
		if existing.Page > 0 {
			page = existing.Page
		} else {
			page = 1
		}
	}
	if req.IsRead {
		if err := s.readState.SavePage(req.Filename, page, true); err != nil {
			slog.Error("study read save_page failed", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to save read state"})
			return
		}
	} else {
		// Ensure unread is stored explicitly while keeping page number.
		if cur := s.readState.Snapshot()[req.Filename]; cur.IsRead {
			if _, err := s.readState.ToggleRead(req.Filename); err != nil {
				slog.Error("study read toggle failed", "error", err)
				writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to update read state"})
				return
			}
		}
	}
	var readAt string
	if s.userData != nil {
		var err error
		readAt, err = s.userData.SetReadAt(req.Category, req.Filename, req.IsRead)
		if err != nil {
			slog.Error("study readAt update failed", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to save read date"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"isRead":  req.IsRead,
		"page":    page,
		"readAt":  readAt,
	})
}

func (s *Server) handleStudyReadingList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.userData == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "message": "Study store not configured"})
		return
	}
	var req struct {
		Items []userdata.ItemRef `json:"items"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid JSON body"})
		return
	}
	saved, err := s.userData.SetReadingList(req.Items)
	if err != nil {
		if errors.Is(err, userdata.ErrInvalidKey) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
			return
		}
		slog.Error("reading list save failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to save reading list"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "items": saved})
}

func (s *Server) handleStudyTabs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.userData == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "message": "Study store not configured"})
		return
	}
	var req struct {
		Tabs      []userdata.OpenTab `json:"tabs"`
		ActiveTab *userdata.ItemRef  `json:"activeTab"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid JSON body"})
		return
	}
	if err := s.userData.SetTabs(req.Tabs, req.ActiveTab); err != nil {
		if errors.Is(err, userdata.ErrInvalidKey) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
			return
		}
		slog.Error("tabs save failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to save tabs"})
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

	// Require a known Content-Length so truncated uploads cannot pass silently.
	if r.ContentLength < 0 {
		writeJSON(w, http.StatusLengthRequired, map[string]any{
			"success": false,
			"message": "Content-Length header is required",
		})
		return
	}
	if r.ContentLength == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Empty PDF payload",
		})
		return
	}
	if r.ContentLength > maxPDFUploadBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
			"success": false,
			"message": "PDF payload too large",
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
	if int64(len(data)) != r.ContentLength {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Incomplete upload: body length does not match Content-Length",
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
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid or truncated PDF bytes received"})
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

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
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
