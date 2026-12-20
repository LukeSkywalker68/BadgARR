package main

import (
	"io"
	"net/http"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// GET /third-party-notices.txt: the licences of the software built into
// BadgARR and of what its Silo proxy serves (internal/notices).
func serveNotices(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	_, _ = io.WriteString(w, badgekit.ThirdPartyNotices)
}
