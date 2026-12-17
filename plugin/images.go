package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/url"
	"strings"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// errNeedsBrowserConversion marks an SVG image: Silo accepts only PNG, JPEG
// and WebP, and SVG badges usually carry text that only a browser renders
// faithfully, so the website sends a PNG of each SVG badge with the profile.
var errNeedsBrowserConversion = errors.New("this badge is an SVG image and BadgARR sent no PNG of it; open the profile on the BadgARR website and save it again")

// isSVGURL reports whether an image address names an SVG file.
func isSVGURL(raw string) bool {
	if strings.HasPrefix(raw, "data:image/svg") {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".svg")
}

// looksLikeSVG sniffs SVG bytes, which http.DetectContentType reports as text.
func looksLikeSVG(data []byte) bool {
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	return bytes.Contains(bytes.ToLower(head), []byte("<svg"))
}

// mediaTypes maps the extension prepareImage returns to the Content-Type
// Silo's upload expects on the file part.
var mediaTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".webp": "image/webp"}

// loadImage reads a badge image from a web address or a data: URI.
func loadImage(ctx context.Context, raw string) ([]byte, error) {
	if strings.HasPrefix(raw, "data:") {
		return decodeDataURI(raw)
	}
	return fetchURL(ctx, raw, maxImageBytes)
}

// decodeDataURI decodes a base64 data: URI such as "data:image/png;base64,...".
func decodeDataURI(raw string) ([]byte, error) {
	header, payload, ok := strings.Cut(raw, ",")
	if !ok || !strings.HasSuffix(header, ";base64") {
		return nil, fmt.Errorf("unsupported inline image")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, fmt.Errorf("unreadable inline image: %w", err)
	}
	if len(data) > maxImageBytes {
		return nil, fmt.Errorf("image is larger than 4 MiB")
	}
	return data, nil
}

// prepareImage returns bytes Silo's image library accepts (PNG, JPEG or
// WebP) and a file extension for them. GIF badges become a PNG of their
// first frame; Silo draws still images.
func prepareImage(data []byte) ([]byte, string, error) {
	contentType := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(contentType, "image/png"):
		return data, ".png", nil
	case strings.HasPrefix(contentType, "image/jpeg"):
		return data, ".jpg", nil
	case strings.HasPrefix(contentType, "image/webp"):
		return data, ".webp", nil
	case strings.HasPrefix(contentType, "image/gif"):
		img, _, err := badgekit.DecodeImage(data) // its first frame
		if err != nil {
			return nil, "", fmt.Errorf("unreadable GIF image: %w", err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), ".png", nil
	case looksLikeSVG(data):
		return nil, "", errNeedsBrowserConversion
	default:
		return nil, "", fmt.Errorf("not an image Silo can use (%s)", contentType)
	}
}
