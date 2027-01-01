package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nav-shubham/icai-go/internal/config"
)

func TestLoadRequiresCredentialsAndNamesEnvPath(t *testing.T) {
	dataDir := t.TempDir()
	libDir := t.TempDir()

	t.Setenv("ICAI_HOME", dataDir)
	t.Setenv("APP_USERNAME", "")
	t.Setenv("APP_PASSWORD", "")

	_, err := config.Load("127.0.0.1", 8000, libDir, "")
	if err == nil {
		t.Fatal("expected error when credentials are missing")
	}
	wantEnv := filepath.Join(dataDir, ".env")
	if !strings.Contains(err.Error(), wantEnv) {
		t.Fatalf("error %q should mention env path %q", err.Error(), wantEnv)
	}
}

func TestLoadReadsDotEnv(t *testing.T) {
	dataDir := t.TempDir()
	libDir := t.TempDir()

	envContent := "# comment\nAPP_USERNAME=\"alice\"\nAPP_PASSWORD='secret'\n"
	if err := os.WriteFile(filepath.Join(dataDir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("ICAI_HOME", dataDir)
	t.Setenv("APP_USERNAME", "")
	t.Setenv("APP_PASSWORD", "")
	// Ensure empty env vars are unset so .env supplies them.
	if err := os.Unsetenv("APP_USERNAME"); err != nil {
		t.Fatal(err)
	}
	if err := os.Unsetenv("APP_PASSWORD"); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load("", 8001, libDir, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Host != "127.0.0.1" {
		t.Fatalf("got host %q, want 127.0.0.1", cfg.Host)
	}
	if cfg.Username != "alice" || cfg.Password != "secret" {
		t.Fatalf("unexpected credentials: %q / %q", cfg.Username, cfg.Password)
	}
}
