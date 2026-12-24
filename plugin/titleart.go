package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// A title's artwork on the plug-in's page: its backdrop and logo behind the
// devices, and the pictures Silo's apps show in the logo's place, which the
// website draws (badgekit.AppRequest).

const (
	// maxTitleArt keeps a picture under the 4 MiB Silo takes from a plug-in.
	maxTitleArt = 3 << 20
	// artWidths asks Silo for pictures no larger than the page shows them.
	artWidths = "?image_size=medium&backdrop_width=1280&logo_width=1000"
	// appPicturesFor bounds the drawing: the website loads icons for it.
	appPicturesFor = 25 * time.Second
)

// titleArt are the signed addresses of a pool title's artwork.
type titleArt struct{ backdrop, logo string }

// itemDetail is a title's own page as Silo gives it.
func (c *SiloClient) itemDetail(ctx context.Context, contentID string) ([]byte, error) {
	resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/catalog/items/"+url.PathEscape(contentID)+artWidths, nil, "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{resp.StatusCode, string(data)}
	}
	return data, nil
}

// title is the pool's title numbered n (previewPoster.ID).
func (p *posterPool) title(n int) (catalogCard, titleArt, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := n % posterSlots
	if n < 0 || n/posterSlots != p.gen || i >= len(p.cards) {
		return catalogCard{}, titleArt{}, false
	}
	return p.cards[i], p.art[n], true
}

func (p *posterPool) keepArt(n int, a titleArt) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n/posterSlots == p.gen {
		if p.art == nil {
			p.art = map[int]titleArt{}
		}
		p.art[n] = a
	}
}

var errNoTitle = errors.New("no such title; shuffle again")

// Art is a title's "backdrop" or "logo"; name is its number and which.
func (p *posterPool) Art(ctx context.Context, c *SiloClient, name string) ([]byte, string, error) {
	num, kind, _ := strings.Cut(name, "-")
	n, err := strconv.Atoi(num)
	if err != nil {
		return nil, "", errNoTitle
	}
	_, art, ok := p.title(n)
	from := map[string]string{"backdrop": art.backdrop, "logo": art.logo}[kind]
	if !ok || from == "" {
		return nil, "", errNoTitle
	}
	return c.picture(ctx, from, maxTitleArt)
}

// AppPictures are the pictures Silo's apps show for the title numbered n.
func (s *Syncer) AppPictures(ctx context.Context, c *SiloClient, pool *posterPool, n int) (*badgekit.AppPictures, error) {
	card, art, ok := pool.title(n)
	if !ok {
		return nil, errNoTitle
	}
	link, _ := s.link(ctx)
	if link == "" {
		return nil, errors.New("pair the plug-in with BadgARR first")
	}
	detail, err := c.itemDetail(ctx, card.ContentID)
	if err != nil {
		return nil, err
	}
	stored, _, err := c.StoredCardOverlays(ctx)
	if err != nil {
		return nil, err
	}
	req := badgekit.AppRequest{Screens: []string{"phone", "tv"}, Title: titleFacts(detail), Overlays: stored}
	out, err := s.askApp(ctx, link, req)
	if err != nil || !out.On {
		return out, err
	}
	req.Images = map[string]string{}
	for _, ref := range out.Need {
		if data, err := c.DownloadImage(ctx, ref); err == nil {
			req.Images[ref] = imageURI(data)
		}
	}
	if art.logo != "" {
		if data, _, err := c.picture(ctx, art.logo, maxTitleArt); err == nil {
			req.Logo = imageURI(data)
		}
	}
	return s.askApp(ctx, link, req)
}

// titleFacts is a title's details without what no badge shows: a long cast
// is most of them.
func titleFacts(detail []byte) string {
	var all map[string]json.RawMessage
	if json.Unmarshal(detail, &all) != nil {
		return string(detail)
	}
	for _, k := range []string{"cast", "crew", "themes", "overview", "tagline", "backdrop_urls"} {
		delete(all, k)
	}
	out, err := json.Marshal(all)
	if err != nil {
		return string(detail)
	}
	return string(out)
}

func imageURI(data []byte) string {
	return "data:" + http.DetectContentType(data) + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func (s *Syncer) askApp(ctx context.Context, link string, ask badgekit.AppRequest) (*badgekit.AppPictures, error) {
	body, err := json.Marshal(ask)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(link, "/")+"/app", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, errors.New("BadgARR did not answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("this needs the BadgARR website of this plug-in's version")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("BadgARR answered %d", resp.StatusCode)
	}
	var out badgekit.AppPictures
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxTitleArt)).Decode(&out); err != nil {
		return nil, errors.New("BadgARR's answer could not be read")
	}
	for screen, uri := range out.Pictures {
		if !strings.HasPrefix(uri, "data:image/png;base64,") {
			delete(out.Pictures, screen)
		}
	}
	return &out, nil
}
