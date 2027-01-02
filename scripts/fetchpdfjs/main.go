package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	pdfjsVersion = "6.5.438"
	pdfjsURL     = "https://github.com/mozilla/pdf.js/releases/download/v" + pdfjsVersion + "/pdfjs-" + pdfjsVersion + "-dist.zip"
	// Verified SHA-256 hex digest of pdfjs-6.5.438-dist.zip (fixes CVE-2024-4367, includes highlight tool).
	expectedSHA256 = "fcbe9ba21d9911843e3502adc178a7f549a524a4055f887bedc942e5490c6ba1"
)

const beforeUnloadPatch = `    <!-- Block iframe beforeunload prompt; parent shell manages unsaved-tab warnings -->
    <script>
      const originalAddEventListener = window.addEventListener;
      window.addEventListener = function(type, listener, options) {
        if (type === 'beforeunload') return;
        originalAddEventListener.call(this, type, listener, options);
      };
    </script>
`

func main() {
	dest := flag.String("dest", filepath.Join("web", "pdfjs"), "destination directory for PDF.js assets")
	printHash := flag.Bool("print-sha256", false, "download and print the SHA-256 digest only")
	flag.Parse()

	if err := run(*dest, *printHash); err != nil {
		fmt.Fprintf(os.Stderr, "fetchpdfjs: %v\n", err)
		os.Exit(1)
	}
}

func run(dest string, printHash bool) error {
	if !printHash {
		marker := filepath.Join(dest, ".pdfjs-version")
		if b, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(b)) == pdfjsVersion {
			fmt.Printf("PDF.js %s already present in %s\n", pdfjsVersion, dest)
			return nil
		}
	}

	fmt.Printf("Downloading %s...\n", pdfjsURL)
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(pdfjsURL)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected HTTP status: %s", resp.Status)
	}

	zipBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read zip: %w", err)
	}

	sum := sha256.Sum256(zipBytes)
	gotHex := hex.EncodeToString(sum[:])
	if printHash {
		fmt.Println(gotHex)
		return nil
	}
	if expectedSHA256 != "" && gotHex != expectedSHA256 {
		return fmt.Errorf("SHA-256 mismatch: got %s, want %s", gotHex, expectedSHA256)
	}

	if err := os.RemoveAll(dest); err != nil {
		return fmt.Errorf("clean %s: %w", dest, err)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dest, err)
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}

	var count int
	var totalBytes int64
	for _, f := range zr.File {
		name := filepath.ToSlash(filepath.Clean(f.Name))
		if strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") || name == "." {
			return fmt.Errorf("unsafe zip entry path: %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		// Skip source maps and sample PDF to keep the embedded binary compact.
		if strings.HasSuffix(name, ".map") || name == "web/compressed.tracemonkey-pldi-09.pdf" {
			continue
		}

		data, err := readZipEntry(f)
		if err != nil {
			return fmt.Errorf("read zip entry %s: %w", name, err)
		}
		if name == "web/viewer.html" {
			data, err = patchViewerHTML(data)
			if err != nil {
				return err
			}
		}

		outPath := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			return err
		}
		count++
		totalBytes += int64(len(data))
	}

	if err := os.WriteFile(filepath.Join(dest, ".pdfjs-version"), []byte(pdfjsVersion+"\n"), 0o644); err != nil {
		return err
	}

	fmt.Printf("Extracted PDF.js %s (%d files, %.2f MiB) to %s [sha256=%s]\n",
		pdfjsVersion, count, float64(totalBytes)/(1024*1024), dest, gotHex)
	return nil
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func patchViewerHTML(data []byte) ([]byte, error) {
	const needle = "<head>"
	if bytes.Contains(data, []byte("Block iframe beforeunload prompt")) {
		return data, nil
	}
	idx := bytes.Index(data, []byte(needle))
	if idx < 0 {
		return nil, errors.New("web/viewer.html missing <head> tag")
	}
	insertAt := idx + len(needle)
	var out bytes.Buffer
	out.Grow(len(data) + len(beforeUnloadPatch) + 1)
	out.Write(data[:insertAt])
	out.WriteByte('\n')
	out.WriteString(beforeUnloadPatch)
	out.Write(data[insertAt:])
	return out.Bytes(), nil
}
