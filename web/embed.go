package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distEmbed embed.FS

//go:embed all:pdfjs
var pdfjsEmbed embed.FS

// DistFS returns the embedded Vite build directory (web/dist).
func DistFS() (fs.FS, error) {
	return fs.Sub(distEmbed, "dist")
}

// PDFJSFS returns the embedded pinned PDF.js viewer directory (web/pdfjs).
func PDFJSFS() (fs.FS, error) {
	return fs.Sub(pdfjsEmbed, "pdfjs")
}
