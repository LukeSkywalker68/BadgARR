package main

import (
	"embed"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The page is built by Vite from web/ into plugin/ui: plugin.html and
// assets/… (hashed file names, so they are cached for good).
//
//go:embed all:ui
var uiFS embed.FS

var assetTypes = map[string]string{
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".map":   "application/json; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".ico":   "image/x-icon",
	".avif":  "image/avif",
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".txt":   "text/plain; charset=utf-8",
	".wasm":  "application/wasm",
}

func pageResponse() *pluginv1.HandleHTTPResponse {
	body, err := uiFS.ReadFile("ui/plugin.html")
	if err != nil {
		return errorResponse(http.StatusInternalServerError, errors.New("the plug-in page is missing from this build"))
	}
	return &pluginv1.HandleHTTPResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":           "text/html; charset=utf-8",
			"Cache-Control":          "no-store",
			"X-Content-Type-Options": "nosniff",
		},
		Body: body,
	}
}

// noticesResponse is the licences of the software built into the plug-in.
func noticesResponse() *pluginv1.HandleHTTPResponse {
	return &pluginv1.HandleHTTPResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":           "text/plain; charset=utf-8",
			"Cache-Control":          "no-cache",
			"X-Content-Type-Options": "nosniff",
		},
		Body: []byte(badgekit.ThirdPartyNotices),
	}
}

// assetResponse serves ui/assets/<name>.
func assetResponse(name string) *pluginv1.HandleHTTPResponse {
	return serveAsset(uiFS, "ui/assets", name)
}

// serveAsset serves dir/name from fsys, refusing anything outside dir.
func serveAsset(fsys fs.FS, dir, name string) *pluginv1.HandleHTTPResponse {
	if name == "" || strings.Contains(name, "\\") || !fs.ValidPath(name) {
		return errorResponse(http.StatusNotFound, errNotFound)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." || seg == "." {
			return errorResponse(http.StatusNotFound, errNotFound)
		}
	}
	body, err := fs.ReadFile(fsys, dir+"/"+name)
	if err != nil {
		return errorResponse(http.StatusNotFound, errNotFound)
	}
	ext := strings.ToLower(path.Ext(name))
	contentType := assetTypes[ext]
	if contentType == "" {
		contentType = mime.TypeByExtension(ext)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return &pluginv1.HandleHTTPResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":           contentType,
			"Cache-Control":          "public, max-age=31536000, immutable",
			"X-Content-Type-Options": "nosniff",
		},
		Body: body,
	}
}
