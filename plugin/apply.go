package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxImageBytes   = 4 << 20 // Silo's upload limit
	maxLibrarySize  = 256     // Silo's image library limit
	maxValueImages  = 32      // valueImages maxProperties in card-overlays.json
	uploadWorkers   = 2
	jobRetention    = time.Hour
	imageNamePrefix = "Nuvio "
)

// Assignment puts one Nuvio badge image on one Silo badge value.
type Assignment struct {
	Target   string `json:"target"` // badge|key
	ImageURL string `json:"imageURL"`
	Name     string `json:"name"`
	// ImageData is a PNG data: URI the import page rendered from an SVG
	// badge, which Silo cannot take as is.
	ImageData string `json:"imageData,omitempty"`
}

// ApplyRequest is the body of POST /api/apply.
type ApplyRequest struct {
	PackName    string       `json:"packName"`
	// Source is the pack's URL, saved with the pack for later.
	Source      string       `json:"source,omitempty"`
	Assignments []Assignment `json:"assignments"`
	// ReplaceExisting clears the existing value images of every badge this
	// import touches, so images from an earlier pack do not linger.
	ReplaceExisting bool `json:"replaceExisting"`
	// EnableBadges turns on badges that receive images.
	EnableBadges bool `json:"enableBadges"`
	// FillCombined gives "DV HDR10", "DV HDR10+" and "DV HLG" the DV image
	// when the pack has no dedicated combined badge.
	FillCombined bool `json:"fillCombined"`
	// ImageScale is the size the artwork is drawn at inside each badge
	// image (0.4 to 1; 0 means 1). Every badge is trimmed of its empty border
	// first, so badges from any pack look the same size in Silo.
	ImageScale float64 `json:"imageScale"`
}

// Job tracks one apply run; the page polls it.
type Job struct {
	mu       sync.Mutex
	ID       string    `json:"id"`
	State    string    `json:"state"` // running | done | failed
	Total    int       `json:"total"`
	Uploaded int       `json:"uploaded"`
	Log      []string  `json:"log"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`
	Summary  string    `json:"summary,omitempty"`
}

func (j *Job) logf(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Log = append(j.Log, fmt.Sprintf(format, args...))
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

func (s *jobStore) add(j *Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, old := range s.jobs {
		if !old.Finished.IsZero() && time.Since(old.Finished) > jobRetention {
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

// validate checks an apply request and returns its assignments grouped by
// image address, in a stable order.
func (r *ApplyRequest) validate() error {
	if len(r.Assignments) == 0 {
		return fmt.Errorf("nothing to import: no badge is assigned to a Silo value")
	}
	perBadge := map[string]int{}
	for _, a := range r.Assignments {
		tg, ok := targetByID[a.Target]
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
	return nil
}

// runApply uploads the images and writes the server-wide Poster badges
// default. It runs in the background; job records progress.
func runApply(ctx context.Context, client *SiloClient, req ApplyRequest, job *Job, shelf *Shelf) {
	fail := func(err error) {
		job.mu.Lock()
		job.State = "failed"
		job.Error = err.Error()
		job.Finished = time.Now()
		job.mu.Unlock()
	}

	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		fail(err)
		return
	}
	if !cfg.ImageUploadsAvailable {
		fail(fmt.Errorf("this Silo server has no storage for badge images (image_uploads_available is false)"))
		return
	}

	scale := req.ImageScale
	if scale == 0 {
		scale = maxImageScale
	}
	if scale < minImageScale || scale > maxImageScale {
		fail(fmt.Errorf("image scale %.2f is outside %.2f to %.2f", scale, minImageScale, maxImageScale))
		return
	}

	// Unique image addresses, in assignment order.
	var urls []string
	names := map[string]string{}
	converted := map[string]string{}
	for _, a := range req.Assignments {
		if _, seen := names[a.ImageURL]; !seen {
			urls = append(urls, a.ImageURL)
			names[a.ImageURL] = a.Name
			converted[a.ImageURL] = a.ImageData
		}
	}
	if len(cfg.Images)+len(urls) > maxLibrarySize {
		job.logf("Warning: Silo's image library holds %d of %d images; uploading %d more may hit the limit (images already in the library are reused).", len(cfg.Images), maxLibrarySize, len(urls))
	}
	job.mu.Lock()
	job.Total = len(urls)
	job.mu.Unlock()

	refs := map[string]string{}
	var refsMu sync.Mutex
	work := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < uploadWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for imageURL := range work {
				ref, err := uploadOne(ctx, client, req.PackName, names[imageURL], imageURL, converted[imageURL], scale)
				job.mu.Lock()
				job.Uploaded++
				job.mu.Unlock()
				if err != nil {
					job.logf("Skipped %s: %v", names[imageURL], err)
					continue
				}
				refsMu.Lock()
				refs[imageURL] = ref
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
		fail(ctx.Err())
		return
	}
	if len(refs) == 0 {
		fail(fmt.Errorf("no image could be uploaded, so nothing was changed"))
		return
	}

	stored, etag, err := client.StoredCardOverlays(ctx)
	if err != nil {
		fail(err)
		return
	}
	doc, err := mergeDocument(stored, req, refs)
	if err != nil {
		fail(err)
		return
	}
	if err := client.SaveCardOverlays(ctx, doc.encoded, etag); err != nil {
		fail(err)
		return
	}
	summary := doc.summary
	if shelf != nil && strings.TrimSpace(req.PackName) != "" {
		err := shelf.Save(ctx, Recipe{
			Name: req.PackName, Source: req.Source, Assignments: req.Assignments,
			FillCombined: req.FillCombined, EnableBadges: req.EnableBadges,
		})
		if err != nil {
			job.logf("Not kept under Saved packs: %v", err)
		} else {
			summary += "\nKept under Saved packs, so you can remove it from Silo and load it again later."
		}
	}
	job.mu.Lock()
	job.State = "done"
	job.Finished = time.Now()
	job.Summary = summary
	job.mu.Unlock()
}

func uploadOne(ctx context.Context, client *SiloClient, pack, name, imageURL, converted string, scale float64) (string, error) {
	var data []byte
	var err error
	if converted != "" {
		// The import page already rendered this (SVG) badge to PNG.
		data, err = decodeDataURI(converted)
	} else {
		data, err = loadImage(ctx, imageURL)
	}
	if err != nil {
		return "", err
	}
	data, ext, err := prepareImage(data)
	if err != nil {
		return "", err
	}
	if data, err = normalizeBadgeScaled(data, scale); err != nil {
		return "", err
	}
	ext = ".png"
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

// mergeDocument applies the uploaded refs to the stored Poster badges
// document. Every field it does not touch, known or not, is kept as stored,
// as card-overlays.md asks of every client.
func mergeDocument(stored string, req ApplyRequest, refs map[string]string) (*mergedDocument, error) {
	doc := map[string]any{}
	if strings.TrimSpace(stored) != "" && strings.TrimSpace(stored) != "null" {
		if err := json.Unmarshal([]byte(stored), &doc); err != nil {
			return nil, fmt.Errorf("the stored Poster badges setting is not valid JSON: %w", err)
		}
	}
	if _, ok := doc["version"]; !ok {
		doc["version"] = 2
	}
	if _, ok := doc["preset"]; !ok {
		doc["preset"] = "classic"
	}
	if _, ok := doc["order"]; !ok {
		doc["order"] = []any{}
	}
	items, _ := doc["items"].(map[string]any)
	if items == nil {
		items = map[string]any{}
	}

	// target id -> ref
	assigned := map[string]string{}
	for _, a := range req.Assignments {
		if ref, ok := refs[a.ImageURL]; ok {
			assigned[a.Target] = ref
		}
	}
	if req.FillCombined {
		for _, tg := range Targets {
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
		tg := targetByID[id]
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
			pos := DefaultPositions[badge]
			if pos == "" {
				pos = "top-left"
			}
			item = map[string]any{"enabled": req.EnableBadges, "position": pos}
		}
		if req.EnableBadges {
			item["enabled"] = true
		}
		if _, ok := item["position"]; !ok {
			item["position"] = DefaultPositions[badge]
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
			return nil, fmt.Errorf("%s would have %d value images; Silo allows %d. Turn on \"Replace existing images\" or assign fewer", badge, len(valueImages), maxValueImages)
		}
		item["valueImages"] = valueImages
		items[badge] = item
		sort.Strings(keys)
		label := BadgeLabels[badge]
		if label == "" {
			label = badge
		}
		lines = append(lines, fmt.Sprintf("%s: %s", label, strings.Join(keys, ", ")))
	}
	doc["items"] = items
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return &mergedDocument{
		encoded: string(encoded),
		summary: fmt.Sprintf("Saved %d badge images to the server-wide Poster badges default.\n%s", len(assigned), strings.Join(lines, "\n")),
	}, nil
}
