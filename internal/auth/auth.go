package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nav-shubham/icai-go/internal/fsutil"
)

const (
	// CookieName is distinct from app.py's "session_token" so cookies do not
	// collide across ports on localhost/127.0.0.1.
	CookieName = "icai_go_session"
	// DefaultSessionTTL is the lifetime of an issued login cookie.
	DefaultSessionTTL = 7 * 24 * time.Hour
	secretFileName    = "session.secret"
	secretByteLen     = 32
)

type sessionPayload struct {
	User string `json:"u"`
	Exp  int64  `json:"exp"`
}

// Manager handles credential validation and persistent signed session cookies.
type Manager struct {
	username string
	password string
	secret   []byte
	ttl      time.Duration
	now      func() time.Time
}

// NewManager loads or creates the persistent HMAC secret in dataDir and
// returns a session manager bound to the configured credentials.
func NewManager(dataDir, username, password string, ttl time.Duration) (*Manager, error) {
	if username == "" || password == "" {
		return nil, errors.New("username and password must be non-empty")
	}
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	secret, err := loadOrCreateSecret(dataDir)
	if err != nil {
		return nil, err
	}
	return &Manager{
		username: username,
		password: password,
		secret:   secret,
		ttl:      ttl,
		now:      time.Now,
	}, nil
}

func loadOrCreateSecret(dataDir string) ([]byte, error) {
	path := filepath.Join(dataDir, secretFileName)
	data, err := os.ReadFile(path)
	if err == nil {
		decoded, decErr := hex.DecodeString(strings.TrimSpace(string(data)))
		if decErr == nil && len(decoded) >= secretByteLen {
			return decoded, nil
		}
		return nil, fmt.Errorf("invalid session secret file %s: expected at least %d hex-encoded bytes", path, secretByteLen)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read session secret %s: %w", path, err)
	}

	secret := make([]byte, secretByteLen)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate session secret: %w", err)
	}
	encoded := []byte(hex.EncodeToString(secret) + "\n")
	if err := fsutil.WriteFileAtomic(dataDir, secretFileName, encoded, 0o600); err != nil {
		return nil, fmt.Errorf("persist session secret %s: %w", path, err)
	}
	return secret, nil
}

func constantTimeEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// CheckCredentials verifies username and password in constant time.
func (m *Manager) CheckCredentials(username, password string) bool {
	uOK := constantTimeEqual(username, m.username)
	pOK := constantTimeEqual(password, m.password)
	return uOK && pOK
}

// SignToken creates a signed, expiring session token.
func (m *Manager) SignToken() (string, time.Time, error) {
	exp := m.now().Add(m.ttl)
	payloadBytes, err := json.Marshal(sessionPayload{
		User: m.username,
		Exp:  exp.Unix(),
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("marshal session payload: %w", err)
	}
	payloadEnc := base64.RawURLEncoding.EncodeToString(payloadBytes)
	sig := m.sign(payloadEnc)
	return payloadEnc + "." + base64.RawURLEncoding.EncodeToString(sig), exp, nil
}

// VerifyToken checks the signature, expiry, and username bound to token.
func (m *Manager) VerifyToken(token string) bool {
	payloadEnc, sigEnc, ok := strings.Cut(token, ".")
	if !ok || payloadEnc == "" || sigEnc == "" {
		return false
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(sigEnc)
	if err != nil {
		return false
	}
	wantSig := m.sign(payloadEnc)
	if !hmac.Equal(gotSig, wantSig) {
		return false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(payloadEnc)
	if err != nil {
		return false
	}
	var payload sessionPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return false
	}
	if m.now().Unix() >= payload.Exp {
		return false
	}
	return constantTimeEqual(payload.User, m.username)
}

func (m *Manager) sign(payloadEnc string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(payloadEnc))
	return mac.Sum(nil)
}

// IsAuthorized reports whether the request carries a valid session cookie.
func (m *Manager) IsAuthorized(r *http.Request) bool {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return false
	}
	return m.VerifyToken(cookie.Value)
}

// SetSessionCookie writes a signed, expiring, HttpOnly, SameSite=Strict cookie.
func (m *Manager) SetSessionCookie(w http.ResponseWriter) error {
	token, exp, err := m.SignToken()
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(m.ttl.Seconds()),
		Expires:  exp,
	})
	return nil
}

// ClearSessionCookie removes the session cookie.
func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}
