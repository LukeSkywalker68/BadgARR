package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Badge art for the pages: a badge image drawn the way the plug-in draws
// it for Silo (badgekit.PreviewBadge), so previews show what Silo will show.
//
//	GET /api/badge-art?u=<image URL>&f=<fill>&b=<border>&s=<tag style>
//	                  &plate=<pack|glass|…>&border=<pack|…>&shape=<rounded|…>
//
// and, for badges made on the website (signed in):
//
//	POST /api/badge-art {"image": "data:image/png;base64,…", "plate": {…}, "look": {…}}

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
	// draws holds as many drawings as run at a time. A page can ask for
	// hundreds of badges at once: drawn all together, they would keep the
	// rest of the site waiting until the last one is done.
	draws chan struct{}
}

type artCall struct {
	done chan struct{}
	data []byte
	err  error
}

func newArtCache() *artCache {
	return &artCache{
		m: map[string][]byte{}, inflight: map[string]*artCall{},
		// One processor stays free for everything else, where there are two.
		draws: make(chan struct{}, max(1, runtime.GOMAXPROCS(0)-1)),
	}
}

// draw is a badge's preview, drawn when its turn comes.
func (c *artCache) draw(raw []byte, plate *badgekit.Plate, look badgekit.Look) ([]byte, error) {
	c.draws <- struct{}{}
	defer func() { <-c.draws }()
	return badgekit.PreviewBadge(raw, plate, look)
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
	ip := a.rateKey(r)
	data, err := a.linkedArt(src, plate, look, func() bool { return a.artLimit.Allow(ip) })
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

// linkedArt is a badge image from its address, drawn with the look, or from
// memory. Only new drawings ask allow: a pack page wants every badge once.
func (a *App) linkedArt(src string, plate *badgekit.Plate, look badgekit.Look, allow func() bool) ([]byte, error) {
	return a.art.get(artKey(src, plate, look), func() ([]byte, error) {
		if !allow() {
			return nil, errArtBusy
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		raw, err := a.fetch.Get(ctx, src, artMaxSource)
		if err != nil {
			return nil, err
		}
		return a.art.draw(raw, plate, look)
	})
}

// artKey names a drawing: the image, its plate and the look.
func artKey(image string, plate *badgekit.Plate, look badgekit.Look) string {
	p := badgekit.Plate{}
	if plate != nil {
		p = *plate
	}
	return strings.Join([]string{image, p.Fill, p.Border, p.Style, look.Plate, look.Border, look.Shape}, "\x00")
}

// assignedArt is an assignment's image as Silo gets it: drawn with the
// profile's look, or as it is without one.
func (a *App) assignedArt(ctx context.Context, as Assignment, look *badgekit.Look, allow func() bool) ([]byte, error) {
	made, isMade := madePNG(cmp.Or(as.ImageData, as.ImageURL))
	if look == nil || !look.Standard {
		if isMade {
			return made, nil
		}
		return a.fetch.Get(ctx, as.ImageURL, artMaxSource)
	}
	if !isMade {
		return a.linkedArt(as.ImageURL, as.Plate, *look, allow)
	}
	return a.madeArtFor(made, as.Plate, *look, allow)
}

// madeArtFor is a made badge's drawing.
func (a *App) madeArtFor(raw []byte, plate *badgekit.Plate, look badgekit.Look, allow func() bool) ([]byte, error) {
	sum := sha256.Sum256(raw)
	return a.art.get(artKey("made\x00"+hex.EncodeToString(sum[:]), plate, look), func() ([]byte, error) {
		if !allow() {
			return nil, errArtBusy
		}
		return a.art.draw(raw, plate, look)
	})
}

// madePNG decodes a made badge's image: a base64 PNG data: URI.
func madePNG(uri string) ([]byte, bool) {
	rest, ok := strings.CutPrefix(uri, "data:image/png;base64,")
	if !ok || len(uri) > maxImageData {
		return nil, false
	}
	data, err := base64.StdEncoding.DecodeString(rest)
	if err != nil || http.DetectContentType(data) != "image/png" {
		return nil, false
	}
	// Its size, from the header: a small PNG can claim a huge picture.
	if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || badgekit.CheckImageSize(cfg.Width, cfg.Height) != nil {
		return nil, false
	}
	return data, true
}

// POST /api/badge-art: a made badge drawn the way the plug-in draws it.
func (a *App) madeArt(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Image string          `json:"image"`
		Plate *badgekit.Plate `json:"plate"`
		Look  badgekit.Look   `json:"look"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxImageData+4096)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("unreadable request"))
		return
	}
	raw, ok := madePNG(in.Image)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the image must be a PNG under 2 MiB and at most %d pixels on a side", badgekit.MaxImageSide))
		return
	}
	look := in.Look
	look.Standard = true
	if err := look.Check(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if p := in.Plate; p != nil {
		for _, c := range []string{p.Fill, p.Border} {
			if _, ok := badgekit.ParseColor(c); c != "" && !ok {
				writeError(w, http.StatusBadRequest, errors.New("unknown plate colour"))
				return
			}
		}
	}
	ip := a.rateKey(r)
	data, err := a.madeArtFor(raw, in.Plate, look, func() bool { return a.artLimit.Allow(ip) })
	if errors.Is(err, errArtBusy) {
		writeError(w, http.StatusTooManyRequests, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Write(data)
}
