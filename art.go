package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Badge art for the pages: a badge image drawn the way the plug-in uploads
// it (badgekit.RenderBadge), so previews show what Silo will show.
//
//	GET /api/badge-art?u=<image URL>&f=<fill>&b=<border>&s=<tag style>
//	                  &plate=<pack|glass|…>&border=<pack|…>&shape=<rounded|…>

const (
	artCacheBytes = 48 << 20
	artMaxSource  = 4 << 20
)

var errArtBusy = errors.New("too many badge drawings; try again in a few minutes")

type artCache struct {
	mu    sync.Mutex
	m     map[string][]byte
	bytes int
	// inflight shares one render between requests for the same badge.
	inflight map[string]*artCall
}

type artCall struct {
	done chan struct{}
	data []byte
	err  error
}

func newArtCache() *artCache {
	return &artCache{m: map[string][]byte{}, inflight: map[string]*artCall{}}
}

func (c *artCache) get(key string, render func() ([]byte, error)) ([]byte, error) {
	c.mu.Lock()
	if data, ok := c.m[key]; ok {
		c.mu.Unlock()
		return data, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-call.done
		return call.data, call.err
	}
	call := &artCall{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	call.data, call.err = render()
	close(call.done)
	c.mu.Lock()
	delete(c.inflight, key)
	if call.err == nil {
		if c.bytes+len(call.data) > artCacheBytes { // full: start over
			c.m, c.bytes = map[string][]byte{}, 0
		}
		c.m[key] = call.data
		c.bytes += len(call.data)
	}
	c.mu.Unlock()
	return call.data, call.err
}

// GET /api/badge-art
func (a *App) badgeArt(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	src := q.Get("u")
	if _, err := cleanURL(src); err != nil || len(src) > 2048 {
		writeError(w, http.StatusBadRequest, errors.New("no badge image address"))
		return
	}
	look := badgekit.Look{Standard: true, Plate: q.Get("plate"), Border: q.Get("border"), Shape: q.Get("shape")}
	if err := look.Check(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var plate *badgekit.Plate
	if f, b, s := q.Get("f"), q.Get("b"), q.Get("s"); f != "" || b != "" || s != "" {
		plate = &badgekit.Plate{Fill: f, Border: b, Style: s}
	}
	key := strings.Join([]string{src, q.Get("f"), q.Get("b"), q.Get("s"), look.Plate, look.Border, look.Shape}, "\x00")
	ip := clientIP(r)
	data, err := a.art.get(key, func() ([]byte, error) {
		// Only new drawings count: a pack page asks for every badge once.
		if !a.artLimit.Allow(ip) {
			return nil, errArtBusy
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		raw, err := a.fetch.Get(ctx, src, artMaxSource)
		if err != nil {
			return nil, err
		}
		return badgekit.RenderBadge(raw, plate, look, 1)
	})
	if errors.Is(err, errArtBusy) {
		writeError(w, http.StatusTooManyRequests, err)
		return
	}
	if err != nil {
		// SVG and broken images: the page shows the image as it is.
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "public, max-age=86400")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Write(data)
}
