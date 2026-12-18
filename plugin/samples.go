package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Poster samples: a few recent titles from Silo's library (poster, file
// name, badge values, ratings) go to BadgARR, so its live preview can show
// this server's own posters and test packs on its own file names.

const (
	samplesEvery  = 12 * time.Hour
	samplesRetry  = time.Hour // after a round that had nothing to send
	sampleMovies  = 7
	sampleEpisode = 5
)

// catalogCard is the part of a Silo catalog card the samples need
// (internal/apiv2/catalog_types.go, CatalogItem).
type catalogCard struct {
	ContentID       string         `json:"content_id"`
	Type            string         `json:"type"`
	Title           string         `json:"title"`
	SeriesTitle     string         `json:"series_title"`
	Season          *int           `json:"season_number"`
	Episode         *int           `json:"episode_number"`
	Year            int            `json:"year"`
	PosterURL       string         `json:"poster_url"`
	SeriesPosterURL string         `json:"series_poster_url"`
	Overlay         map[string]any `json:"overlay_summary"`
	IMDb            *float64       `json:"rating_imdb"`
	TMDb            *float64       `json:"rating_tmdb"`
	RTCritic        *float64       `json:"rating_rt_critic"`
	RTAudience      *float64       `json:"rating_rt_audience"`
}

// catalogCards lists the newest titles of one type.
func (c *SiloClient) catalogCards(ctx context.Context, kind string, limit int) ([]catalogCard, error) {
	q := url.Values{"type": {kind}, "sort": {"-added_at"}, "limit": {strconv.Itoa(limit)}, "image_size": {"small"}, "skip_total": {"true"}}
	resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/catalog?"+q.Encode(), nil, "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{resp.StatusCode, string(data)}
	}
	var page struct {
		Items []catalogCard `json:"items"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, fmt.Errorf("reading Silo's catalog: %w", err)
	}
	return page.Items, nil
}

// fileName is the name of the item's preferred file; Silo shows it to
// administrators only, so it may be empty.
func (c *SiloClient) fileName(ctx context.Context, contentID string) string {
	resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/catalog/items/"+url.PathEscape(contentID)+"/versions", nil, "", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		return ""
	}
	var out struct {
		Versions []struct {
			FileName string `json:"file_name"`
		} `json:"versions"`
	}
	if json.Unmarshal(data, &out) != nil {
		return ""
	}
	for _, v := range out.Versions {
		if v.FileName != "" {
			return v.FileName
		}
	}
	return ""
}

// posterData downloads a poster as a data: URI. Silo's poster links are
// signed, so they need no credentials; the credentials are only tried on
// Silo's own address, never sent to another host.
func (c *SiloClient) posterData(ctx context.Context, raw string) (string, error) {
	if raw == "" {
		return "", errors.New("no poster")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	base, _ := url.Parse(c.BaseURL)
	abs := base.ResolveReference(u)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return "", errors.New("not a web address")
	}
	get := func(auth bool) (*http.Response, []byte, error) {
		if auth {
			return c.do(ctx, http.MethodGet, abs.RequestURI(), nil, "", map[string]string{"Accept": "image/*"})
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, abs.String(), nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Accept", "image/*")
		req.Header.Set("User-Agent", userAgent)
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, nil, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, badgekit.MaxSamplePoster+1))
		return resp, data, err
	}
	resp, data, err := get(false)
	sameHost := abs.Host == base.Host
	if err == nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && sameHost {
		resp, data, err = get(true)
	}
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("poster answered %d", resp.StatusCode)
	}
	if len(data) > badgekit.MaxSamplePoster {
		return "", errors.New("poster too large")
	}
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return "", fmt.Errorf("poster is %s", ct)
	}
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// releaseWords turn Silo's badge values into the words release names use,
// for titles whose file name Silo does not show.
var releaseWords = map[string]string{
	"4K": "2160p", "UHD": "2160p", "Dolby Vision": "DV", "Dolby Atmos": "Atmos", "Dolby TrueHD": "TrueHD",
	"DTS-HD MA": "DTS-HD.MA", "E-AC-3": "DDP", "EAC3": "DDP", "AC3": "DD", "HEVC": "x265", "H.265": "x265",
	"H.264": "x264", "AVC": "x264", "Blu-ray": "BluRay", "Remux": "REMUX",
}

var nameJunk = regexp.MustCompile(`[^A-Za-z0-9+.\-]+`)

// madeUpName builds a release name from the title and its badge values.
func madeUpName(cd catalogCard, badges map[string]string) string {
	words := []string{}
	title := cd.Title
	if cd.Type == "episode" && cd.SeriesTitle != "" {
		title = cd.SeriesTitle
		if cd.Season != nil && cd.Episode != nil {
			title += fmt.Sprintf(" S%02dE%02d", *cd.Season, *cd.Episode)
		}
	} else if cd.Year > 0 {
		title += fmt.Sprintf(" %d", cd.Year)
	}
	words = append(words, title)
	for _, k := range []string{"resolution", "release_type", "edition", "hdr", "audio", "audio_channels", "video_codec"} {
		v := badges[k]
		if w, ok := releaseWords[v]; ok {
			v = w
		}
		if v != "" {
			words = append(words, v)
		}
	}
	return strings.Trim(nameJunk.ReplaceAllString(strings.Join(words, "."), "."), ".")
}

func sampleOf(cd catalogCard) badgekit.Sample {
	s := badgekit.Sample{Title: cd.Title, Year: cd.Year, Kind: cd.Type, Badges: map[string]string{}, Ratings: map[string]float64{}}
	if cd.Type == "episode" {
		s.Series = cd.SeriesTitle
		if cd.Season != nil {
			s.Season = *cd.Season
		}
		if cd.Episode != nil {
			s.Episode = *cd.Episode
		}
	}
	for k, v := range cd.Overlay {
		if str, ok := v.(string); ok && str != "" {
			s.Badges[k] = str
		}
	}
	for id, v := range map[string]*float64{"rating_imdb": cd.IMDb, "rating_tmdb": cd.TMDb, "rating_rt": cd.RTCritic, "rating_rt_audience": cd.RTAudience} {
		if v != nil {
			s.Ratings[id] = *v
		}
	}
	return s
}

// cardKey names a card's title, as Sample.Key does. A title without a year
// adds its content id, as its file name is not known yet.
func cardKey(cd catalogCard) string {
	k := sampleOf(cd).Key()
	if cd.Year == 0 && cd.Type != "episode" {
		k += "|" + cd.ContentID
	}
	return k
}

// CollectSamples reads Silo's newest movies and episodes.
func CollectSamples(ctx context.Context, c *SiloClient) ([]badgekit.Sample, error) {
	movies, errM := c.catalogCards(ctx, "movie", sampleMovies+3)
	episodes, errE := c.catalogCards(ctx, "episode", sampleEpisode+3)
	if errM != nil && errE != nil {
		return nil, errM
	}
	var out []badgekit.Sample
	seen := map[string]bool{} // Silo can list one title twice: two files of a movie
	take := func(list []catalogCard, n int) {
		got := 0
		for _, cd := range list {
			if got >= n || len(out) >= badgekit.MaxSamples || ctx.Err() != nil {
				return
			}
			s := sampleOf(cd)
			if seen[cardKey(cd)] {
				continue
			}
			poster := cd.PosterURL
			if cd.Type == "episode" && cd.SeriesPosterURL != "" {
				poster = cd.SeriesPosterURL
			}
			data, err := c.posterData(ctx, poster)
			if err != nil {
				continue
			}
			seen[cardKey(cd)] = true
			s.Poster = data
			if s.FileName = c.fileName(ctx, cd.ContentID); s.FileName == "" {
				s.FileName = madeUpName(cd, s.Badges)
			}
			out = append(out, s)
			got++
		}
	}
	take(movies, sampleMovies)
	take(episodes, sampleEpisode)
	return out, nil
}

// sendSamples posts the samples and library values to the website's sync link.
func (s *Syncer) sendSamples(ctx context.Context, link string, items []badgekit.Sample, lib map[string][]badgekit.LibraryValue) error {
	body, err := json.Marshal(badgekit.SamplesReport{Items: items, Library: lib})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(link, "/")+"/samples", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("BadgARR answered %d", resp.StatusCode)
	}
	return nil
}

// maybeSamples sends fresh samples after a good check, at most every
// samplesEvery (or now, when forced), in the background. They are read and
// sent only while the check's fence holds: not to a link that was unlinked
// or replaced, nor from a Silo the settings no longer name.
func (s *Syncer) maybeSamples(f fence, force bool) {
	link := f.link
	if s.collect == nil || link == "" || !s.holds(context.Background(), f) {
		return
	}
	s.mu.Lock()
	due := s.st.OK && (force || time.Since(s.st.SamplesSent) > samplesEvery || (s.library != nil && s.st.LibrarySent.IsZero()))
	if !due || s.sampling {
		s.mu.Unlock()
		return
	}
	s.sampling = true
	s.st.SamplesSent = time.Now() // a failure waits for the next round too
	if s.library != nil {
		s.st.LibrarySent = s.st.SamplesSent
	}
	// Unlink and a new pairing cancel the job (halt).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	s.stopSamples = cancel
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			s.sampling, s.stopSamples = false, nil
			s.mu.Unlock()
		}()
		defer cancel()
		client := s.rt.siloClient(ctx)
		if !client.HasCredentials() || !s.holds(ctx, f) {
			return
		}
		items, err := s.collect(ctx, client)
		var lib map[string][]badgekit.LibraryValue
		if s.library != nil {
			lib = s.library(ctx, client)
		}
		if err != nil || len(items) == 0 {
			s.logger.Info("no poster samples for BadgARR", "error", err)
			if len(lib) == 0 {
				// Nothing to send: try again in an hour, not samplesEvery.
				s.mu.Lock()
				s.st.SamplesSent = time.Now().Add(samplesRetry - samplesEvery)
				s.mu.Unlock()
				s.save(ctx)
				return
			}
			items = nil
		}
		if err := s.guard(ctx, f)(func() error { return s.sendSamples(ctx, link, items, lib) }); err != nil {
			s.logger.Warn("poster samples not sent", "error", err)
			return
		}
		s.save(ctx)
	}()
}

// previewPoster is a random title for the plug-in page's preview.
type previewPoster struct {
	Title   string             `json:"title"`
	Year    int                `json:"year,omitempty"`
	Kind    string             `json:"kind"`
	Series  string             `json:"series,omitempty"`
	Season  int                `json:"season,omitempty"`
	Episode int                `json:"episode,omitempty"`
	Image   string             `json:"image"` // usable from the page (same origin as Silo)
	Badges  map[string]string  `json:"badges,omitempty"`
	Ratings map[string]float64 `json:"ratings,omitempty"`
}

// posterPool keeps recent titles with posters for a few minutes: their
// poster links are signed and short-lived. The page loads each poster
// through the plug-in (Image), which reads it from Silo with its own
// credentials, so a poster shows whatever kind of link Silo gives.
type posterPool struct {
	mu     sync.Mutex
	at     time.Time
	gen    int // counts refreshes; a poster's number names its generation
	cards  []catalogCard
	images map[int][]byte
}

const (
	posterPoolFor = 10 * time.Minute
	// posterSlots spaces the generations in a poster's number
	// (gen*posterSlots + index): a pool holds at most 80 titles.
	posterSlots = 1000
)

// Random picks a title with a poster, other than skip.
func (p *posterPool) Random(ctx context.Context, c *SiloClient, skip string) (*previewPoster, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.at) > posterPoolFor || len(p.cards) == 0 {
		var all []catalogCard
		seen := map[string]bool{}
		for _, kind := range []string{"movie", "series"} {
			cards, err := c.catalogCards(ctx, kind, 40)
			if err != nil && len(all) == 0 && kind == "series" {
				return nil, err
			}
			for _, cd := range cards {
				if k := cardKey(cd); cd.PosterURL != "" && !seen[k] {
					seen[k] = true
					all = append(all, cd)
				}
			}
		}
		if len(all) == 0 {
			return nil, errors.New("Silo has no titles with posters yet")
		}
		p.cards, p.at, p.images = all, time.Now(), map[int][]byte{}
		p.gen++
	}
	// Any title but skip; skip itself only when the pool has nothing else.
	var others []int
	for j, cd := range p.cards {
		if cd.Title != skip {
			others = append(others, j)
		}
	}
	i := rand.IntN(len(p.cards))
	if len(others) > 0 {
		i = others[rand.IntN(len(others))]
	}
	pick := p.cards[i]
	s := sampleOf(pick)
	return &previewPoster{Title: s.Title, Year: s.Year, Kind: s.Kind, Series: s.Series, Season: s.Season, Episode: s.Episode,
		Image: fmt.Sprintf("api/poster-image/%d?at=%d", p.gen*posterSlots+i, p.at.Unix()), Badges: s.Badges, Ratings: s.Ratings}, nil
}

// Image is the poster numbered n (Random's image address), read from
// Silo. A number from an earlier pool names no poster: its index may now
// be another title.
func (p *posterPool) Image(ctx context.Context, c *SiloClient, n int) ([]byte, string, error) {
	p.mu.Lock()
	i := n % posterSlots
	if n < 0 || n/posterSlots != p.gen || i >= len(p.cards) {
		p.mu.Unlock()
		return nil, "", errors.New("no such poster; shuffle again")
	}
	if data, ok := p.images[i]; ok {
		p.mu.Unlock()
		return data, http.DetectContentType(data), nil
	}
	raw, gen := p.cards[i].PosterURL, p.gen
	p.mu.Unlock()
	uri, err := c.posterData(ctx, raw)
	if err != nil {
		return nil, "", err
	}
	data, err := decodeDataURI(uri)
	if err != nil {
		return nil, "", err
	}
	p.mu.Lock()
	if p.gen == gen && p.images != nil && len(p.images) < 60 { // not into a newer pool
		p.images[i] = data
	}
	p.mu.Unlock()
	return data, http.DetectContentType(data), nil
}
