package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/titlelogo"
)

// Badges in Silo's own apps (off by default; Rating Icons). The apps draw a
// title page themselves, so no script can add to it, but each shows the
// title's logo, a picture whose address Silo gives with the title's details
// (GET /api/v2/catalog/items/{id}). On its way through the Silo proxy that
// address becomes one of BadgARR's: the same logo with the badges and scores
// below or beside it. A title without a logo gets a picture with its name in
// type, as the app would show it. What the picture shows is taken out of the
// details, so the app doesn't show it a second time as text.
//
// Whatever goes wrong or takes too long, the app gets Silo's answer as it is.
// Browsers are left alone (they have the web player script), and so are
// seasons, episodes and titles that have no logo and a name in letters
// BadgARR's font lacks.

const (
	// proxyLogoPath is where the drawn logos are.
	proxyLogoPath = proxyPrefix + "title-logo/"
	// appLogoWait is how long an app waits for a new picture. One that takes
	// longer is ready when the title is opened again.
	appLogoWait  = 2 * time.Second
	appDrawFor   = 30 * time.Second // the most time a drawing may take
	appChartWait = time.Second      // and the rank charts within it
	appLogoFor   = time.Hour        // then drawn anew: Silo's logo may have changed
	appRetryFor  = 5 * time.Minute  // the same, when a picture was missing
	maxAppItem   = 8 << 20          // larger details pass through as they are
	maxAppLogo   = 12 << 20
	maxAppIcon   = 4 << 20
	appLogoBytes = 48 << 20 // of drawn logos kept in memory
	maxAppIcons  = 200
	maxAppDocs   = 256
	appDocFor    = 2 * time.Minute
)

// appLogos is what the apps' logos need kept.
type appLogos struct {
	mu     sync.Mutex
	drawn  map[string]*appPicture // by what they show
	served map[string]*appPicture // by their address' name
	bytes  int
	busy   map[string]chan struct{}
	icons  map[string]*appIcon
	docs   map[string]*appDoc
	silo   *http.Client
	draws  chan struct{} // as many drawings at a time as it holds
	wait   time.Duration // appLogoWait (longer in tests, on slow machines)
	// web downloads icons from their sites, and logos from Silo's file storage.
	web func(ctx context.Context, address string, limit int64) ([]byte, error)
}

type appPicture struct {
	name  string // its address: a hash of data
	data  []byte
	shows []string  // the badges on it
	until time.Time // drawn anew after this
	used  time.Time
}

type appIcon struct {
	done  chan struct{}
	pic   *titlelogo.Pic
	until time.Time // of a failed one: when to try again
}

type appDoc struct {
	doc   *overlayDoc
	until time.Time
}

func newAppLogos(web func(context.Context, string, int64) ([]byte, error), guarded func() bool) *appLogos {
	return &appLogos{
		web:   web,
		drawn: map[string]*appPicture{}, served: map[string]*appPicture{}, busy: map[string]chan struct{}{},
		icons: map[string]*appIcon{}, docs: map[string]*appDoc{}, draws: make(chan struct{}, 3), wait: appLogoWait,
		silo: &http.Client{
			Transport:     siloTransport(guarded),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// appTitle is an app's request for a title's details that gets badges.
type appTitle struct {
	layout titlelogo.Layout
	icons  RatingIcons
}

type appTitleKey struct{}

func appTitleOf(ctx context.Context) *appTitle {
	t, _ := ctx.Value(appTitleKey{}).(*appTitle)
	return t
}

var appItemPath = regexp.MustCompile(`^/api/v2/catalog/items/[^/]+$`)

// appLayout is the space the app that asks has for a title's logo. Silo's
// apps say what they are with every request; a browser says "web".
func appLayout(h http.Header) (titlelogo.Layout, bool) {
	family, platform := strings.ToLower(h.Get("X-Silo-Client-Family")), strings.ToLower(h.Get("X-Silo-Device-Platform"))
	switch {
	case family == "tv", family == "" && (platform == "tvos" || platform == "android-tv" || platform == "roku"):
		return titlelogo.TV, true
	case family == "desktop", family == "" && platform == "macos":
		return titlelogo.Mac, true
	case family == "mobile", family == "tablet", family == "" && (platform == "ios" || platform == "android"):
		l := titlelogo.Phone
		// An iPad's title page starts at the left.
		l.Left = family == "tablet" && platform == "ios"
		return l, true
	}
	return titlelogo.Layout{}, false
}

// appRequest says whether a request is an app's for a title that gets
// badges: nil when it isn't, or they are off.
func (a *App) appRequest(r *http.Request) *appTitle {
	if r.Method != http.MethodGet || !appItemPath.MatchString(r.URL.Path) {
		return nil
	}
	l, ok := appLayout(r.Header)
	if !ok {
		return nil
	}
	saved, err := a.store.OwnerRatingIcons(r.Context())
	if err != nil || !saved.Icons.App {
		return nil
	}
	return &appTitle{layout: l, icons: saved.Icons}
}

// addAppLogo gives an app the title's details with the badges in the logo.
func (a *App) addAppLogo(resp *http.Response, t *appTitle) error {
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Encoding") != "" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAppItem+1))
	if err != nil {
		return err
	}
	out := []byte(nil)
	if len(body) <= maxAppItem {
		out = a.withAppLogo(resp.Request, t, body)
	}
	if out == nil {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
		return nil
	}
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(out))
	resp.ContentLength = int64(len(out))
	resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
	// Silo's validators name its own answer, not this one.
	resp.Header.Del("ETag")
	resp.Header.Del("Last-Modified")
	return nil
}

// withAppLogo is a title's details with the drawn logo, or nil to leave them
// as they are.
func (a *App) withAppLogo(req *http.Request, t *appTitle, body []byte) []byte {
	title, err := parseSiloTitle(body)
	if err != nil || title.Type != "movie" && title.Type != "series" {
		return nil
	}
	var name *titlelogo.Pic
	if title.LogoURL == "" {
		if name, err = titlelogo.Name(title.Title); err != nil {
			slog.Debug("silo apps: no badges for a title without a logo", "err", err)
			return nil
		}
	}
	// Not cut short when the app stops waiting: the next visit has it then.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(req.Context()), appDrawFor)
	done := make(chan *appPicture, 1)
	go func() {
		defer cancel()
		var p *appPicture
		defer func() {
			if e := recover(); e != nil {
				slog.Error("silo apps: drawing a title's badges failed", "err", e)
				p = nil
			}
			done <- p
		}()
		var err error
		if p, err = a.appLogo(ctx, req, t, title, name); err != nil {
			slog.Debug("silo apps: no badges for a title", "err", err)
		}
	}()
	wait := time.NewTimer(a.appLogos.wait)
	defer wait.Stop()
	var p *appPicture
	select {
	case p = <-done:
	case <-wait.C:
	case <-req.Context().Done():
	}
	if p == nil {
		return nil
	}
	var item map[string]json.RawMessage
	if json.Unmarshal(body, &item) != nil {
		return nil
	}
	item["logo_url"], _ = json.Marshal(proxyLogoPath + p.name + ".png")
	for _, b := range p.shows {
		switch {
		case b == "year":
			delete(item, "year")
		case b == "age":
			delete(item, "content_rating")
		case slices.Contains(appScores, b):
			// An empty list: without one the apps go back to IMDb's and TMDB's.
			item["ratings"] = json.RawMessage("[]")
		}
	}
	out, err := json.Marshal(item)
	if err != nil {
		return nil
	}
	return out
}

// appLogo is the picture for a title, drawn or from memory. name is for one
// without a logo.
func (a *App) appLogo(ctx context.Context, req *http.Request, t *appTitle, title *siloTitle, name *titlelogo.Pic) (*appPicture, error) {
	rows := appRows(t.icons, title, a.appOverlays(ctx, req), a.appRankCharts(ctx, t.icons))
	if len(rows) == 0 {
		return nil, errors.New("nothing to show for it")
	}
	// Silo signs a logo's address anew each time; the path is what names it.
	logo, _, _ := strings.Cut(title.LogoURL, "?")
	words := ""
	if name != nil {
		words = title.Title
	}
	sum := sha256.New()
	if err := json.NewEncoder(sum).Encode([]any{version, t.layout, logo, words, rows}); err != nil {
		return nil, err
	}
	key := hex.EncodeToString(sum.Sum(nil))
	return a.appLogos.picture(ctx, key, func() (*appPicture, error) {
		if name != nil {
			drawn, missing := a.appPictures(ctx, rows)
			return composeLogo(name, drawn, t.layout, missing)
		}
		type got struct {
			b   []byte
			err error
		}
		wait := make(chan got, 1)
		go func() {
			b, err := a.siloLogo(ctx, req, title.LogoURL)
			wait <- got{b, err}
		}()
		drawn, missing := a.appPictures(ctx, rows)
		file := <-wait
		if file.err != nil {
			return nil, file.err
		}
		pic, err := titlelogo.Open(file.b)
		if err != nil {
			return nil, err
		}
		return composeLogo(pic, drawn, t.layout, missing)
	})
}

// composeLogo draws a logo, or a name, with the rows below it.
func composeLogo(logo *titlelogo.Pic, rows []titlelogo.Row, l titlelogo.Layout, missing bool) (*appPicture, error) {
	data, shows, err := titlelogo.Compose(logo, rows, l)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(data)
	p := &appPicture{name: hex.EncodeToString(hash[:16]), data: data, shows: shows, until: time.Now().Add(appLogoFor)}
	if missing {
		p.until = time.Now().Add(appRetryFor)
	}
	return p, nil
}

// picture is the one under key, or draw's: one drawing for all who wait.
func (l *appLogos) picture(ctx context.Context, key string, draw func() (*appPicture, error)) (*appPicture, error) {
	for {
		l.mu.Lock()
		if p := l.drawn[key]; p != nil && time.Now().Before(p.until) {
			p.used = time.Now()
			l.mu.Unlock()
			return p, nil
		}
		wait := l.busy[key]
		if wait == nil {
			break
		}
		l.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		l.mu.Lock()
		p := l.drawn[key]
		l.mu.Unlock()
		if p == nil || !time.Now().Before(p.until) {
			return nil, errors.New("it could not be drawn")
		}
	}
	done := make(chan struct{})
	l.busy[key] = done
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.busy, key)
		l.mu.Unlock()
		close(done)
	}()
	select {
	case l.draws <- struct{}{}:
		defer func() { <-l.draws }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p, err := draw()
	if err != nil {
		return nil, err
	}
	l.keep(key, p)
	return p, nil
}

// keep remembers a picture, and forgets those not used for the longest time
// when there are too many.
func (l *appLogos) keep(key string, p *appPicture) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p.used = time.Now()
	if old := l.served[p.name]; old == nil {
		l.bytes += len(p.data)
	}
	l.served[p.name], l.drawn[key] = p, p
	for l.bytes > appLogoBytes && len(l.served) > 1 {
		var last *appPicture
		for _, q := range l.served {
			if q != p && (last == nil || q.used.Before(last.used)) {
				last = q
			}
		}
		delete(l.served, last.name)
		l.bytes -= len(last.data)
		for k, q := range l.drawn {
			if q.name == last.name {
				delete(l.drawn, k)
			}
		}
	}
}

// GET /__badgarr/title-logo/{file} (proxy): a drawn logo. Its address names
// what is in it, so an app may keep it for good.
func (a *App) proxyLogo(w http.ResponseWriter, r *http.Request) {
	name, _ := strings.CutSuffix(r.PathValue("file"), ".png")
	l := a.appLogos
	l.mu.Lock()
	p := l.served[name]
	if p != nil {
		p.used = time.Now()
	}
	l.mu.Unlock()
	h := w.Header()
	if p == nil {
		// Forgotten (BadgARR started again). Not "not found", which the apps
		// remember: they ask again.
		h.Set("Cache-Control", "no-store")
		http.Error(w, "This picture is gone; open the title again.", http.StatusServiceUnavailable)
		return
	}
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("ETag", `"`+name+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(p.data))
}

// ---------- what the badges are made of

// appRankCharts are the rank charts, or none when MDBList takes too long:
// they are there the next time.
func (a *App) appRankCharts(ctx context.Context, ri RatingIcons) map[string]rankChart {
	names := ri.appCharts()
	x := a.ratingsLookup(ctx)
	if len(names) == 0 || x == nil || x.key == "" {
		return nil
	}
	done := make(chan map[string]rankChart, 1)
	go func() { done <- x.rankCharts(ctx, names) }()
	select {
	case c := <-done:
		return c
	case <-time.After(appChartWait):
		return nil
	}
}

// askSilo asks Silo for more on behalf of the app whose request (as sent on
// to Silo) this is: with its sign-in, which goes nowhere else.
func (a *App) askSilo(ctx context.Context, app *http.Request, path, query string) ([]byte, error) {
	base := a.conf().SiloURL
	if base == nil {
		return nil, errors.New("no address for Silo")
	}
	u := base.JoinPath(path)
	u.RawQuery = query
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header = app.Header.Clone()
	for _, h := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since", "Accept-Encoding", "Content-Type", "Content-Length"} {
		req.Header.Del(h)
	}
	req.Header.Set("Accept", "application/json")
	req.Host = app.Host
	b, _, err := a.appLogos.read(req, maxAppItem)
	return b, err
}

// read does a request to Silo; next is where a redirect leads.
func (l *appLogos) read(req *http.Request, limit int64) (body []byte, next string, err error) {
	resp, err := l.silo.Do(req)
	if err != nil {
		return nil, "", errors.New("Silo did not answer")
	}
	defer resp.Body.Close()
	if to := resp.Header.Get("Location"); to != "" && resp.StatusCode/100 == 3 {
		return nil, to, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("Silo answered %d", resp.StatusCode)
	}
	if body, err = io.ReadAll(io.LimitReader(resp.Body, limit+1)); err != nil {
		return nil, "", err
	}
	if int64(len(body)) > limit {
		return nil, "", errors.New("Silo's answer is too large")
	}
	return body, "", nil
}

// appOverlays are Silo's poster badge settings for the app's profile: its
// own when it has chosen, else the server's. nil when Silo doesn't say.
func (a *App) appOverlays(ctx context.Context, app *http.Request) *overlayDoc {
	who := sha256.New()
	for _, h := range []string{"Authorization", "Cookie", "X-Profile-Id", "X-Profile-Token"} {
		fmt.Fprintf(who, "%q\n", app.Header.Values(h))
	}
	key := string(who.Sum(nil))
	l := a.appLogos
	l.mu.Lock()
	kept := l.docs[key]
	l.mu.Unlock()
	if kept != nil && time.Now().Before(kept.until) {
		return kept.doc
	}
	var own *overlayDoc
	var wg sync.WaitGroup
	wg.Go(func() {
		b, err := a.askSilo(ctx, app, "/api/v2/settings/values/effective", "keys=ui.card_overlays")
		if err != nil {
			return
		}
		var values struct {
			Items []struct {
				Key    string          `json:"key"`
				Source string          `json:"source"`
				Value  json.RawMessage `json:"value"`
			} `json:"items"`
		}
		_ = json.Unmarshal(b, &values)
		for _, v := range values.Items {
			if v.Key == "ui.card_overlays" && v.Source != "" && v.Source != "default" {
				own = parseOverlayDoc(v.Value)
			}
		}
	})
	var server struct {
		Defaults json.RawMessage `json:"defaults"`
		Images   []struct {
			Ref string `json:"ref"`
		} `json:"images"`
	}
	b, err := a.askSilo(ctx, app, "/api/v2/settings/overlay-config", "")
	if err == nil {
		err = json.Unmarshal(b, &server)
	}
	wg.Wait()
	doc, until := own, time.Now().Add(appDocFor)
	if doc == nil {
		doc = parseOverlayDoc(server.Defaults)
	}
	if err != nil {
		until = time.Now().Add(10 * time.Second)
	} else if doc != nil && server.Images != nil {
		doc.known = map[string]bool{}
		for _, i := range server.Images {
			doc.known[i.Ref] = true
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.docs) >= maxAppDocs {
		clear(l.docs)
	}
	l.docs[key] = &appDoc{doc, until}
	return doc
}

// siloLogo downloads a title's logo from the address Silo gave: Silo's own,
// or its file storage's.
func (a *App) siloLogo(ctx context.Context, app *http.Request, address string) ([]byte, error) {
	base := a.conf().SiloURL
	if base == nil {
		return nil, errors.New("no address for Silo")
	}
	for range 4 {
		u, err := url.Parse(address)
		if err != nil {
			return nil, errors.New("the logo's address can't be read")
		}
		if u.Host != "" && !strings.EqualFold(u.Host, app.Host) && !strings.EqualFold(u.Host, base.Host) {
			return a.appLogos.web(ctx, address, maxAppLogo)
		}
		at := base.JoinPath(u.EscapedPath())
		at.RawQuery = u.RawQuery
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Host = app.Host
		req.Header.Set("User-Agent", "BadgARR/"+version)
		req.Header.Set(proxyLoopHeader, "1")
		b, next, err := a.appLogos.read(req, maxAppLogo)
		if err != nil || next == "" {
			return b, err
		}
		address = next
	}
	return nil, errors.New("the logo's address leads on and on")
}

// appPictures are the rows with their pictures. A score whose icon can't be
// had shows its site's name; another badge is left out. missing says so.
func (a *App) appPictures(ctx context.Context, rows []appRow) (out []titlelogo.Row, missing bool) {
	other := map[string]string{} // each picture once, with its stand-in
	for _, r := range rows {
		for _, b := range r.Badges {
			if b.Pic != "" {
				other[b.Pic] = b.Other
			}
		}
	}
	pics := map[string]*titlelogo.Pic{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for src, instead := range other {
		wg.Go(func() {
			p := a.appIcon(ctx, src)
			if p == nil && instead != "" {
				p = a.appIcon(ctx, instead)
			}
			mu.Lock()
			defer mu.Unlock()
			if pics[src] = p; p == nil {
				missing = true
			}
		})
	}
	wg.Wait()
	for _, r := range rows {
		row := titlelogo.Row{Gap: r.Gap, Last: r.Last, Spill: r.Spill}
		for _, b := range r.Badges {
			icon := pics[b.Pic]
			if icon != nil && icon.Blank() || b.Pic != "" && icon == nil && b.Name == "" {
				row.Last = row.Last && b.ID != "studio"
				continue
			}
			if icon != nil && (b.Ratio > 0 || b.Plate) {
				own := *icon
				own.Ratio, own.Plate = b.Ratio, b.Plate
				icon = &own
			}
			row.Badges = append(row.Badges, titlelogo.Badge{ID: b.ID, Icon: icon, Size: b.Size, Name: b.Name, Text: b.Text, Note: b.Note, Box: b.Box, Chip: b.Chip})
		}
		out = append(out, row)
	}
	return out, missing
}

// appIcon is a small picture by its source (appBadge.Pic), kept in memory;
// nil when it can't be had.
func (a *App) appIcon(ctx context.Context, src string) *titlelogo.Pic {
	l := a.appLogos
	l.mu.Lock()
	i := l.icons[src]
	if i != nil {
		select {
		case <-i.done:
			if i.pic == nil && time.Now().After(i.until) {
				i = nil
			}
		default:
		}
	}
	if i != nil {
		l.mu.Unlock()
		select {
		case <-i.done:
			return i.pic
		case <-ctx.Done():
			return nil
		}
	}
	if len(l.icons) >= maxAppIcons {
		clear(l.icons)
	}
	i = &appIcon{done: make(chan struct{})}
	l.icons[src] = i
	l.mu.Unlock()
	defer close(i.done)
	b, err := a.appIconFile(ctx, src)
	if err == nil {
		i.pic, err = titlelogo.OpenIcon(b)
	}
	if err != nil {
		i.pic, i.until = nil, time.Now().Add(appRetryFor)
		slog.Warn("silo apps: a badge's picture could not be loaded; trying again later", "picture", src, "err", err)
	}
	return i.pic
}

func (a *App) appIconFile(ctx context.Context, src string) ([]byte, error) {
	kind, name, _ := strings.Cut(src, ":")
	switch kind {
	case "own":
		if b, ok := ownPictures[name]; ok {
			return b, nil
		}
	case "mark":
		if f, ok := ageFiles[name]; ok {
			return f.body, nil
		}
	case "silo":
		if base := a.conf().SiloURL; base != nil {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath("/api/v2/overlay-images/", name).String(), nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("User-Agent", "BadgARR/"+version)
			req.Header.Set(proxyLoopHeader, "1")
			b, _, err := a.appLogos.read(req, maxAppIcon)
			return b, err
		}
	case "https":
		return a.appLogos.web(ctx, src, maxAppIcon)
	}
	return nil, errors.New("there is no such picture")
}

// ---------- the preview on the Rating Icons page

// sampleOverlays has an image for each of the made-up titles' values: a
// plain badge with these words, as the user's own images are in Silo.
var sampleOverlays = map[string][2]string{ // badge -> value, words
	"resolution": {"2160p", "4K"}, "hdr": {"DV", "DOLBY VISION"}, "audio": {"Atmos", "ATMOS"}, "audio_channels": {"7.1", "7.1"},
	"video_codec": {"H.265", "HEVC"}, "container": {"MKV", "MKV"}, "release_type": {"BluRay", "BLU-RAY"}, "edition": {"IMAX", "IMAX"},
	"studio": {"Studio", "STUDIO"}, "network": {"Network", "NETWORK"},
}

const sampleOverlayPic = "silo:sample-"

// sampleTitle is a made-up film or series, its logo and its places on the charts.
func sampleTitle(tv bool) (*siloTitle, *overlayDoc, map[string]rankChart, []byte) {
	score := func(src string, v, votes float64) siloScore { return siloScore{src, v, votes} }
	t := &siloTitle{
		Type: "movie", IMDb: "tt0000001", Year: 2025, Rating: "PG-13", Studios: []string{"Studio"}, Countries: []string{"US"},
		Overlay: siloOverlay{Resolution: "2160p", HDR: "DV", Audio: "Atmos", Channels: "7.1", Codec: "H.265", Container: "MKV", ReleaseType: "BluRay", Edition: "IMAX"},
		RatingValues: []siloScore{score("imdb", 85, 412000), score("tmdb", 82, 3900), score("rt_critic", 93, 286), score("rt_audience", 95, 2500), score("metacritic", 84, 52),
			score("letterboxd", 84, 304400), score("trakt", 86, 1800), score("rogerebert", 87.5, 0), score("tvdb", 84, 0)},
	}
	name, wide := "NORTHERN LIGHTS", 860
	if tv {
		t.Type, t.Rating, t.Episodes, t.FirstAired, t.LastAired, t.Networks = "series", "TV-MA", 12, "2024-01-01", "2026-01-01", []string{"Network"}
		t.RatingValues = slices.DeleteFunc(t.RatingValues, func(s siloScore) bool { return s.Source == "letterboxd" || s.Source == "rogerebert" })
		t.Overlay = siloOverlay{}
		name, wide = "PAPER MOON", 600
	}
	doc := &overlayDoc{items: map[string]overlayEntry{}}
	for badge, v := range sampleOverlays {
		doc.items[badge] = overlayEntry{Enabled: true, ValueImages: map[string]any{v[0]: strings.TrimPrefix(sampleOverlayPic, "silo:") + badge}}
	}
	place := func(n int) rankChart {
		return rankChart{"movie": {t.IMDb: {n}}, "show": {t.IMDb: {n}}}
	}
	logo := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d 78"><text x="%d" y="76" text-anchor="middle" font-size="104" font-weight="700" textLength="%d" fill="#fff">%s</text></svg>`, wide, wide/2, wide-6, name)
	return t, doc, map[string]rankChart{"popular": place(13), "streaming": place(28), "voted": place(6)}, []byte(logo)
}

// POST /api/rating-icons/app-preview {icons, screen, series}: a made-up
// title's logo with the badges as chosen, saved or not.
func (a *App) appPreview(w http.ResponseWriter, r *http.Request, _ *User) {
	var in struct {
		Icons  RatingIcons `json:"icons"`
		Screen string      `json:"screen"` // phone, mac or tv
		Series bool        `json:"series"`
	}
	in.Icons = defaultRatingIcons()
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	ri := in.Icons
	ri.App, ri.Posters, ri.Drawn = true, false, nil // the posters' logos don't matter here
	if err := ri.check(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.artLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errArtBusy)
		return
	}
	layout := titlelogo.Phone
	switch in.Screen {
	case "mac":
		layout = titlelogo.Mac
	case "tv":
		layout = titlelogo.TV
	}
	title, doc, charts, logo := sampleTitle(in.Series)
	rows := appRows(ri, title, doc, charts)
	for _, row := range rows {
		for i := range row.Badges {
			if badge, ok := strings.CutPrefix(row.Badges[i].Pic, sampleOverlayPic); ok {
				row.Badges[i] = appBadge{ID: row.Badges[i].ID, Chip: "image", Text: sampleOverlays[badge][1]}
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), appDrawFor)
	defer cancel()
	drawn, missing := a.appPictures(ctx, rows)
	var p *appPicture
	pic, err := titlelogo.Open(logo)
	if err == nil {
		p, err = composeLogo(pic, drawn, layout, missing)
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	_, _ = w.Write(p.data)
}
