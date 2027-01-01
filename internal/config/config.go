package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Config holds validated runtime paths and credentials.
type Config struct {
	Host       string
	Port       int
	LibraryDir string
	DataDir    string
	EnvPath    string
	UIDir      string
	Username   string
	Password   string
}

// DefaultToolDataRoot returns the platform default ToolData parent folder.
func DefaultToolDataRoot() string {
	if runtime.GOOS == "windows" {
		return `D:\ToolData`
	}
	return "/mnt/d/ToolData"
}

// DefaultLibraryDir returns the platform default ICAI library path.
func DefaultLibraryDir() string {
	if runtime.GOOS == "windows" {
		return `D:\PythonTools\icai`
	}
	return "/mnt/d/PythonTools/icai"
}

// ResolveDataDir resolves the persistent data directory (ICAI_HOME or ToolData/icai).
// When using the default location, it fails if ToolData itself is missing.
func ResolveDataDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("ICAI_HOME")); override != "" {
		if err := os.MkdirAll(override, 0o700); err != nil {
			return "", fmt.Errorf("create ICAI_HOME directory %q: %w", override, err)
		}
		return override, nil
	}

	toolData := DefaultToolDataRoot()
	info, err := os.Stat(toolData)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf(
			"ToolData directory not found at %s (mount the shared drive or set ICAI_HOME to override)",
			toolData,
		)
	}

	dataDir := filepath.Join(toolData, "icai")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", fmt.Errorf("create data directory %q: %w", dataDir, err)
	}
	return dataDir, nil
}

// ResolveLibraryDir returns the library directory using flag override, env var, or default.
func ResolveLibraryDir(flagValue string) (string, error) {
	libDir := strings.TrimSpace(flagValue)
	if libDir == "" {
		libDir = strings.TrimSpace(os.Getenv("ICAI_LIBRARY_DIR"))
	}
	if libDir == "" {
		libDir = DefaultLibraryDir()
	}

	info, err := os.Stat(libDir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf(
			"library directory not found at %s (override with --library or ICAI_LIBRARY_DIR)",
			libDir,
		)
	}
	return libDir, nil
}

// LoadDotEnv parses simple KEY=VALUE entries from path without overriding
// environment variables that are already set.
func LoadDotEnv(path string) (map[string]string, error) {
	values := make(map[string]string)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return values, nil
		}
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if key == "" {
			continue
		}
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		values[key] = val
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return values, nil
}

// Load resolves paths, reads <dataDir>/.env, and enforces required credentials.
func Load(host string, port int, libraryFlag, uiDir string) (Config, error) {
	if host == "" {
		host = "127.0.0.1"
	}
	if port <= 0 || port > 65535 {
		return Config{}, fmt.Errorf("invalid port %d: must be between 1 and 65535", port)
	}

	dataDir, err := ResolveDataDir()
	if err != nil {
		return Config{}, err
	}
	libDir, err := ResolveLibraryDir(libraryFlag)
	if err != nil {
		return Config{}, err
	}

	envPath := filepath.Join(dataDir, ".env")
	fileEnv, err := LoadDotEnv(envPath)
	if err != nil {
		return Config{}, err
	}

	lookup := func(key string) string {
		if v, ok := os.LookupEnv(key); ok {
			return v
		}
		return fileEnv[key]
	}

	username := lookup("APP_USERNAME")
	password := lookup("APP_PASSWORD")
	if username == "" || password == "" {
		return Config{}, fmt.Errorf(
			"missing required credentials: set APP_USERNAME and APP_PASSWORD in %s (or in the environment)",
			envPath,
		)
	}

	return Config{
		Host:       host,
		Port:       port,
		LibraryDir: libDir,
		DataDir:    dataDir,
		EnvPath:    envPath,
		UIDir:      strings.TrimSpace(uiDir),
		Username:   username,
		Password:   password,
	}, nil
}
