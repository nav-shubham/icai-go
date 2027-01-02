package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/nav-shubham/icai-go/internal/auth"
	"github.com/nav-shubham/icai-go/internal/config"
	"github.com/nav-shubham/icai-go/internal/index"
	"github.com/nav-shubham/icai-go/internal/library"
	"github.com/nav-shubham/icai-go/internal/readstate"
	"github.com/nav-shubham/icai-go/internal/server"
	"github.com/nav-shubham/icai-go/internal/userdata"
	"github.com/nav-shubham/icai-go/web"
)

var version = "dev"

func main() {
	host := flag.String("host", "127.0.0.1", "bind host address")
	port := flag.Int("port", 8000, "listen port")
	libFlag := flag.String("library", "", "override library directory (or ICAI_LIBRARY_DIR)")
	uiDir := flag.String("ui-dir", "", "serve index.html, login.html, and pdfjs/ from this directory")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("icai", version)
		return
	}

	if err := run(*host, *port, *libFlag, *uiDir); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(host string, port int, libFlag, uiDir string) error {
	cfg, err := config.Load(host, port, libFlag, uiDir)
	if err != nil {
		return err
	}

	authMgr, err := auth.NewManager(cfg.DataDir, cfg.Username, cfg.Password, auth.DefaultSessionTTL)
	if err != nil {
		return err
	}

	indexPath := filepath.Join(cfg.LibraryDir, "scratch", "journal_index.json")
	legacyReadPath := filepath.Join(cfg.LibraryDir, "scratch", "read_articles.json")

	readStore, err := readstate.Open(cfg.DataDir, legacyReadPath)
	if err != nil {
		return err
	}

	userStore, err := userdata.Open(cfg.DataDir)
	if err != nil {
		return err
	}

	lib, err := library.Open(cfg.LibraryDir, cfg.DataDir)
	if err != nil {
		return err
	}
	defer lib.Close()

	var uiFS, pdfjsFS fs.FS
	if cfg.UIDir != "" {
		uiFS = os.DirFS(cfg.UIDir)
		pdfjsPath := filepath.Join(cfg.UIDir, "pdfjs")
		if info, err := os.Stat(pdfjsPath); err == nil && info.IsDir() {
			pdfjsFS = os.DirFS(pdfjsPath)
		}
	} else {
		embedded, err := web.DistFS()
		if err != nil {
			return fmt.Errorf("load embedded UI: %w", err)
		}
		embeddedPDFJS, err := web.PDFJSFS()
		if err != nil {
			return fmt.Errorf("load embedded PDF.js: %w", err)
		}
		uiFS = embedded
		pdfjsFS = embeddedPDFJS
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

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("ICAI reader listening",
			"url", "http://"+addr,
			"library", cfg.LibraryDir,
			"data", cfg.DataDir,
			"version", version,
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
}
