package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

const (
	maxImageBytes  = 4 << 20 // Silo's upload limit
	maxLibrarySize = 256     // Silo's image library limit
	maxValueImages = 32      // valueImages maxProperties in card-overlays.json
	uploadWorkers  = 2
	jobRetention   = time.Hour
	// imageNamePrefix starts the name of every image the plug-in uploads;
	// legacyImagePrefix is the old Nuvio Badges plug-in's, whose images are
	// still recognized (and cleaned up).
	imageNamePrefix   = "BadgARR "
	legacyImagePrefix = "Nuvio "
)

// ApplyRequest is a profile from the website as the plug-in applies it.
type ApplyRequest struct {
	badgekit.Apply
	// ImageScale is the size the artwork is drawn at inside each badge
	// image (0.4 to 1; 0 means 1). Every badge is trimmed of its empty
	// border first, so badges from any pack look the same size in Silo.
	ImageScale float64
	// StyleSize, when above 0, is written as style.size in the same
	// document write as the images (1 removes it: the preset's own size).
	StyleSize float64
}

// Job tracks one sync run; the page polls it.
type Job struct {
	mu       sync.Mutex
	ID       string    `json:"id"`
	State    string    `json:"state"` // running | done | failed
	Total    int       `json:"total"`
	Uploaded int       `json:"uploaded"`
	Log      []string  `json:"log"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
	Summary  string    `json:"summary,omitempty"`
}

func newJob() *Job {
	return &Job{ID: newJobID(), State: "running", Started: time.Now(), Log: []string{}}
}

func (j *Job) logf(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Log = append(j.Log, fmt.Sprintf(format, args...))
}

func (j *Job) end(state, summary string, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.State, j.Summary, j.Finished = state, summary, time.Now()
	if err != nil {
		j.Error = err.Error()
	}
}

func (j *Job) snapshot() []byte {
	j.mu.Lock()
	defer j.mu.Unlock()
	data, _ := json.Marshal(j)
	return data
}

type jobStore struct {
	mu   sync.Mutex
	jobs map[string]*Job
}

func newJobStore() *jobStore { return &jobStore{jobs: map[string]*Job{}} }

func (s *jobStore) add(j *Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, old := range s.jobs {
		old.mu.Lock()
		expired := !old.Finished.IsZero() && time.Since(old.Finished) > jobRetention
		old.mu.Unlock()
		if expired {
			delete(s.jobs, id)
		}
	}
	s.jobs[j.ID] = j
}

func (s *jobStore) get(id string) *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[id]
}

func (s *jobStore) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		j.mu.Lock()
		r := j.State == "running"
		j.mu.Unlock()
		if r {
			return true
		}
	}
	return false
}

func newJobID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// validate checks a profile before anything is changed.
func (r *ApplyRequest) validate() error {
	perBadge := map[string]int{}
	for _, a := range r.Assignments {
		tg, ok := badgekit.TargetByID[a.Target]
		if !ok {
			return fmt.Errorf("unknown Silo badge value %q", a.Target)
		}
		if !strings.HasPrefix(a.ImageURL, "https://") && !strings.HasPrefix(a.ImageURL, "http://") && !strings.HasPrefix(a.ImageURL, "data:image/") {
			return fmt.Errorf("badge %q has no image address", a.Name)
		}
		perBadge[tg.Badge]++
	}
	for badge, n := range perBadge {
		if n > maxValueImages {
			return fmt.Errorf("Silo allows at most %d images per badge; %s has %d", maxValueImages, badge, n)
		}
	}
	if r.BadgeSize != 0 && !badgekit.ValidLevel(r.BadgeSize) {
		return fmt.Errorf("the badge size must be between %.0f%% and %.0f%%", badgekit.MinLevel*100, badgekit.MaxLevel*100)
	}
	return validateRatings(r.Ratings)
}

// runApply uploads the profile's images and writes them, and the badge
// size when the profile sets one, into the server-wide Poster badges
// default in one write. job records progress; the summary says what
// changed.
func runApply(ctx context.Context, client *SiloClient, req ApplyRequest, job *Job) (string, error) {
	refs := map[string]string{}
	if len(req.Assignments) > 0 {
		cfg, err := client.OverlayConfig(ctx)
		if err != nil {
			return "", err
		}
		if !cfg.ImageUploadsAvailable {
			return "", errors.New("this Silo server has no storage for badge images (image_uploads_available is false)")
		}
		scale := req.ImageScale
		if scale == 0 {
			scale = badgekit.MaxImageScale
		}
		if scale < badgekit.MinImageScale || scale > badgekit.MaxImageScale {
			return "", fmt.Errorf("image scale %.2f is outside %.2f to %.2f", scale, badgekit.MinImageScale, badgekit.MaxImageScale)
		}

		// Unique badge images (an image with another plate is another
		// one), in assignment order.
		var urls []string
		first := map[string]badgekit.Assignment{}
		for _, a := range req.Assignments {
			if _, seen := first[a.ArtKey()]; !seen {
				urls = append(urls, a.ArtKey())
				first[a.ArtKey()] = a
			}
		}
		if len(cfg.Images)+len(urls) > maxLibrarySize {
			job.logf("Warning: Silo's image library holds %d of %d images; uploading %d more may hit the limit (images already in the library are reused).", len(cfg.Images), maxLibrarySize, len(urls))
		}
		job.mu.Lock()
		job.Total = len(urls)
		job.mu.Unlock()

		var refsMu sync.Mutex
		work := make(chan string)
		var wg sync.WaitGroup
		for i := 0; i < uploadWorkers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for key := range work {
					a := first[key]
					ref, err := uploadOne(ctx, client, req.PackName, a, req.Look, scale)
					job.mu.Lock()
					job.Uploaded++
					job.mu.Unlock()
					if err != nil {
						job.logf("Skipped %s: %v", a.Name, err)
						continue
					}
					refsMu.Lock()
					refs[key] = ref
					refsMu.Unlock()
				}
			}()
		}
		for _, u := range urls {
			select {
			case work <- u:
			case <-ctx.Done():
			}
		}
		close(work)
		wg.Wait()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if len(refs) == 0 {
			return "", errors.New("no badge image could be uploaded, so nothing was changed")
		}
	}
	if len(refs) == 0 && req.StyleSize == 0 {
		return "", nil
	}

	stored, etag, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return "", err
	}
	doc, err := mergeDocument(stored, req, refs)
	if err != nil {
		return "", err
	}
	if err := client.SaveCardOverlays(ctx, doc.encoded, etag); err != nil {
		return "", err
	}
	return doc.summary, nil
}

// uploadOne uploads one badge image: drawn the standard way when the
// profile has a Look (badgekit.RenderBadge), else trimmed and scaled.
func uploadOne(ctx context.Context, client *SiloClient, pack string, a badgekit.Assignment, look *badgekit.Look, scale float64) (string, error) {
	name, imageURL := a.Name, a.ImageURL
	var data []byte
	var err error
	if a.ImageData != "" {
		// The website already rendered this (SVG) badge to PNG.
		data, err = decodeDataURI(a.ImageData)
	} else {
		data, err = loadImage(ctx, imageURL)
	}
	if err != nil {
		return "", err
	}
	data, _, err = prepareImage(data)
	if err != nil {
		return "", err
	}
	if look != nil && look.Standard {
		data, err = badgekit.RenderBadge(data, a.Plate, *look, scale)
	} else {
		data, err = normalizeBadgeScaled(data, scale)
	}
	if err != nil {
		return "", err
	}
	const ext = ".png"
	label := imageNamePrefix + strings.TrimSpace(name)
	if pack != "" {
		label = imageNamePrefix + strings.TrimSpace(pack) + ": " + strings.TrimSpace(name)
	}
	if r := []rune(label); len(r) > 64 {
		label = string(r[:64])
	}
	filename := "badge" + ext
	if !strings.HasPrefix(imageURL, "data:") {
		base := path.Base(strings.SplitN(imageURL, "?", 2)[0])
		filename = strings.TrimSuffix(base, path.Ext(base)) + ext
	}
	return client.UploadImage(ctx, label, filename, mediaTypes[ext], data)
}

type mergedDocument struct {
	encoded string
	summary string
}

// mergeDocument applies the uploaded refs, and the style size when set, to
// the stored Poster badges document. Every field it does not touch, known
// or not, is kept as stored, as card-overlays.md asks of every client.
func mergeDocument(stored string, req ApplyRequest, refs map[string]string) (*mergedDocument, error) {
	doc, err := decodeDocument(stored)
	if err != nil {
		return nil, err
	}
	items := doc["items"].(map[string]any)

	// target id -> ref
	assigned := map[string]string{}
	for _, a := range req.Assignments {
		if ref, ok := refs[a.ArtKey()]; ok {
			assigned[a.Target] = ref
		}
	}
	if req.FillCombined {
		for _, tg := range badgekit.Targets {
			if len(tg.Parts) == 0 {
				continue
			}
			if _, ok := assigned[tg.ID()]; ok {
				continue
			}
			if ref, ok := assigned[tg.Badge+"|"+tg.Parts[0]]; ok {
				assigned[tg.ID()] = ref
			}
		}
	}

	perBadge := map[string]map[string]string{}
	for id, ref := range assigned {
		tg := badgekit.TargetByID[id]
		if perBadge[tg.Badge] == nil {
			perBadge[tg.Badge] = map[string]string{}
		}
		perBadge[tg.Badge][tg.Key] = ref
	}

	var lines []string
	badges := make([]string, 0, len(perBadge))
	for b := range perBadge {
		badges = append(badges, b)
	}
	sort.Strings(badges)
	for _, badge := range badges {
		item, _ := items[badge].(map[string]any)
		if item == nil {
			pos := badgekit.DefaultPositions[badge]
			if pos == "" {
				pos = "top-left"
			}
			item = map[string]any{"enabled": req.EnableBadges, "position": pos}
		}
		if req.EnableBadges {
			item["enabled"] = true
		}
		if _, ok := item["position"]; !ok {
			item["position"] = badgekit.DefaultPositions[badge]
		}
		valueImages := map[string]any{}
		if existing, ok := item["valueImages"].(map[string]any); ok && !req.ReplaceExisting {
			valueImages = existing
		}
		keys := make([]string, 0, len(perBadge[badge]))
		for key, ref := range perBadge[badge] {
			valueImages[key] = ref
			keys = append(keys, key)
		}
		if len(valueImages) > maxValueImages {
			return nil, fmt.Errorf("%s would have %d value images; Silo allows %d", badge, len(valueImages), maxValueImages)
		}
		item["valueImages"] = valueImages
		items[badge] = item
		sort.Strings(keys)
		label := badgekit.BadgeLabels[badge]
		if label == "" {
			label = badge
		}
		lines = append(lines, fmt.Sprintf("  %s: %s", label, strings.Join(keys, ", ")))
	}

	// The profile's places for badges: a badge Silo has an entry for moves;
	// one it has none for is left to Silo's default.
	var moved []string
	movedBadges := make([]string, 0, len(req.Positions))
	for b := range req.Positions {
		movedBadges = append(movedBadges, b)
	}
	sort.Strings(movedBadges)
	for _, badge := range movedBadges {
		pos := req.Positions[badge]
		item, ok := items[badge].(map[string]any)
		if !ok || !badgekit.RatingPositions[pos] {
			continue
		}
		if item["position"] != pos {
			item["position"] = pos
			label := badgekit.BadgeLabels[badge]
			if label == "" {
				label = badge
			}
			moved = append(moved, label)
		}
	}

	var summary []string
	if len(assigned) > 0 {
		summary = append(summary, fmt.Sprintf("Badge images: %s.", plural(len(assigned), "badge value")))
		summary = append(summary, lines...)
	}
	if len(moved) > 0 {
		summary = append(summary, "Moved: "+strings.Join(moved, ", ")+".")
	}
	if line := setSiloStyle(doc, req.SiloStyle); line != "" {
		summary = append(summary, line)
	}
	if req.StyleSize > 0 {
		setStyleSize(doc, req.StyleSize)
		summary = append(summary, sizeLine(req))
	}
	encoded, err := encodeDocument(doc)
	if err != nil {
		return nil, err
	}
	return &mergedDocument{encoded: encoded, summary: strings.Join(summary, "\n")}, nil
}

// setStyleSize sets style.size, keeping the other style fields; 1 removes
// it, since absent means the preset's own size.
func setStyleSize(doc map[string]any, size float64) {
	style, _ := doc["style"].(map[string]any)
	if style == nil {
		style = map[string]any{}
	}
	if size == 1 {
		delete(style, "size")
	} else {
		style["size"] = size
	}
	if len(style) == 0 {
		delete(doc, "style")
	} else {
		doc["style"] = style
	}
}

func sizeLine(req ApplyRequest) string {
	level := req.BadgeSize
	if level == 0 {
		level = req.StyleSize
	}
	line := fmt.Sprintf("Badge size: %.0f%%", level*100)
	if req.ImageScale > 0 && req.ImageScale < badgekit.MaxImageScale {
		line += fmt.Sprintf(" (Silo at %.0f%%, badge artwork drawn at %.0f%%)", req.StyleSize*100, req.ImageScale*100)
	}
	return line + "."
}

// setSiloStyle writes the style of Silo's own text badges (the preset and
// style fields of card-overlays.json): "" leaves a field, "default" clears
// it so the preset decides. It answers a summary line, "" when unchanged.
func setSiloStyle(doc map[string]any, st *badgekit.SiloStyle) string {
	if st == nil {
		return ""
	}
	style, _ := doc["style"].(map[string]any)
	if style == nil {
		style = map[string]any{}
	}
	var said []string
	put := func(field string, v any, label string) {
		if v == nil {
			delete(style, field)
		} else {
			style[field] = v
		}
		said = append(said, label)
	}
	if st.Preset != "" {
		doc["preset"] = st.Preset
		said = append(said, "look "+st.Preset)
	}
	switch st.Shape {
	case "":
	case "default":
		put("shape", nil, "shape from the look")
	default:
		put("shape", st.Shape, "shape "+st.Shape)
	}
	switch st.Weight {
	case "":
	case "default":
		put("fontWeight", nil, "weight from the look")
	default:
		put("fontWeight", st.Weight, "weight "+st.Weight)
	}
	switch st.Letters {
	case "":
	case "default":
		put("uppercase", nil, "letters from the look")
	default:
		put("uppercase", st.Letters == "capitals", "letters "+st.Letters)
	}
	switch st.Shadow {
	case "":
	case "default":
		put("shadow", nil, "shadow from the look")
	default:
		put("shadow", st.Shadow == "on", "shadow "+st.Shadow)
	}
	for _, c := range []struct{ v, field, label string }{{st.Fill, "background", "fill"}, {st.Text, "textColor", "text"}} {
		switch c.v {
		case "":
		case "default":
			put(c.field, nil, c.label+" from the look")
		default:
			put(c.field, c.v, c.label+" "+c.v)
		}
	}
	switch st.Border {
	case "":
	case "default":
		delete(style, "borderColor")
		put("borderWidth", nil, "border from the look")
	case "none":
		delete(style, "borderColor")
		put("borderWidth", 0, "no border")
	case "subtle":
		style["borderColor"] = "#FFFFFF59"
		put("borderWidth", 1, "subtle border")
	case "strong":
		style["borderColor"] = "#FFFFFFD9"
		put("borderWidth", 2, "strong border")
	}
	if len(style) == 0 {
		delete(doc, "style")
	} else {
		doc["style"] = style
	}
	if len(said) == 0 {
		return ""
	}
	return "Silo's text badges: " + strings.Join(said, ", ") + "."
}
