package auth_test

import (
	"testing"
	"time"

	"github.com/nav-shubham/icai-go/internal/auth"
)

func TestSessionsSurviveRestartAndExpire(t *testing.T) {
	dataDir := t.TempDir()

	m1, err := auth.NewManager(dataDir, "reader", "pw123", time.Hour)
	if err != nil {
		t.Fatalf("NewManager m1: %v", err)
	}
	if !m1.CheckCredentials("reader", "pw123") {
		t.Fatal("expected valid credentials to pass")
	}
	if m1.CheckCredentials("reader", "wrong") {
		t.Fatal("expected wrong password to fail")
	}

	token, _, err := m1.SignToken()
	if err != nil {
		t.Fatalf("SignToken: %v", err)
	}

	// Simulate restart: new Manager loads persisted session.secret.
	m2, err := auth.NewManager(dataDir, "reader", "pw123", time.Hour)
	if err != nil {
		t.Fatalf("NewManager m2: %v", err)
	}
	if !m2.VerifyToken(token) {
		t.Fatal("expected token signed before restart to remain valid")
	}
	if m2.VerifyToken(token + "x") {
		t.Fatal("expected tampered token to be rejected")
	}

	// Changing credentials invalidates existing tokens.
	m3, err := auth.NewManager(dataDir, "other", "pw123", time.Hour)
	if err != nil {
		t.Fatalf("NewManager m3: %v", err)
	}
	if m3.VerifyToken(token) {
		t.Fatal("expected token for old username to be rejected")
	}

	// Expired token is rejected.
	shortMgr, err := auth.NewManager(dataDir, "reader", "pw123", 1*time.Nanosecond)
	if err != nil {
		t.Fatalf("NewManager shortMgr: %v", err)
	}
	expiredTok, _, err := shortMgr.SignToken()
	if err != nil {
		t.Fatalf("SignToken expired: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if shortMgr.VerifyToken(expiredTok) {
		t.Fatal("expected expired token to be rejected")
	}
}
