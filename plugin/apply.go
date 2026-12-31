package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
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
	maxImageBytes  = 4 << 20                 // Silo's upload limit
	maxLibrarySize = 256                     // Silo's image library limit
	maxValueImages = badgekit.MaxValueImages // valueImages maxProperties in card-overlays.json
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
	// blankRefs are the blank images (badgekit.BlankPNG) in Silo's
	// library: a value they hide that the profile no longer hides gets
	// Silo's text badge back. ownRefs are all the images this plug-in put
	// there: replacing removes them from every badge, also from those the
	// profile has no image for.
	blankRefs, ownRefs map[string]bool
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
		tg, ok := badgekit.FindTarget(a.Target)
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

// applyResult is what runApply did.
type applyResult struct {
	summary string
	// skipped names each badge image that could not be uploaded, with why
	// ("4K: …"). The badge values it was for keep the image they had.
	skipped []string
	// applied counts the profile's assignments Silo now shows.
	applied int
	// scales are the artwork scales of the images uploaded (ref -> scale).
	scales map[string]float64
	// shown is every image ref the written document's badge values show;
	// nil when nothing was written.
	shown map[string]bool
}

// writeGuard runs one write to Silo or the website, or refuses it with
// errStale when the sync that started it no longer may write (Syncer.guard).
type writeGuard func(write func() error) error

// errStale stops a sync whose link or settings changed while it ran.
var errStale = errors.New("the BadgARR link or the plug-in's settings changed while the sync ran, so it stopped")

// uploadKey names the badge image an assignment uploads: its ArtKey (the
// address and plate), and the PNG the website rendered of it when there is
// one, so one address rendered two ways is two uploads.
func uploadKey(a badgekit.Assignment) string {
	if a.ImageData == "" {
		return a.ArtKey()
	}
	sum := sha256.Sum256([]byte(a.ImageData))
	return a.ArtKey() + "|" + hex.EncodeToString(sum[:8])
}

// runApply uploads the profile's images and writes them, the badge size
// when the profile sets one, and the badges' places into the server-wide
// Poster badges default in one write. job records progress. An image that
// cannot be uploaded is skipped (result.skipped): its badge values keep
// their current image, even when the profile replaces existing images.
// guard (nil: none) runs every upload and the write.
func runApply(ctx context.Context, client *SiloClient, req ApplyRequest, job *Job, guard writeGuard) (applyResult, error) {
	if guard == nil {
		guard = func(write func() error) error { return write() }
	}
	res := applyResult{scales: map[string]float64{}}
	refs := map[string]string{}
	if len(req.Assignments) > 0 {
		cfg, err := client.OverlayConfig(ctx)
		if err != nil {
			return res, err
		}
		if !cfg.ImageUploadsAvailable {
			return res, errors.New("this Silo server has no storage for badge images (image_uploads_available is false)")
		}
		scale := req.ImageScale
		if scale == 0 {
			scale = badgekit.MaxImageScale
		}
		if scale < badgekit.MinImageScale || scale > badgekit.MaxImageScale {
			return res, fmt.Errorf("image scale %.2f is outside %.2f to %.2f", scale, badgekit.MinImageScale, badgekit.MaxImageScale)
		}

		// Unique badge images (an image with another plate or rendering is
		// another one), in assignment order.
		var urls []string
		first := map[string]badgekit.Assignment{}
		for _, a := range req.Assignments {
			if _, seen := first[uploadKey(a)]; !seen {
				urls = append(urls, uploadKey(a))
				first[uploadKey(a)] = a
			}
		}
		req.blankRefs, req.ownRefs = map[string]bool{}, map[string]bool{}
		for _, img := range cfg.Images {
			if _, _, own := splitImageName(img.Name); own {
				req.ownRefs[img.Ref] = true
			}
			if img.Name == imageNamePrefix+badgekit.BlankName {
				req.blankRefs[img.Ref] = true
			}
		}
		if len(cfg.Images)+len(urls) > maxLibrarySize {
			job.logf("Warning: Silo's image library holds %d of %d images; uploading %d more may hit the limit (images already in the library are reused).", len(cfg.Images), maxLibrarySize, len(urls))
		}
		job.mu.Lock()
		job.Total = len(urls)
		job.mu.Unlock()

		var refsMu sync.Mutex
		failures := map[string]string{} // upload key -> why its upload failed
		stale := false
		work := make(chan string)
		var wg sync.WaitGroup
		for i := 0; i < uploadWorkers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for key := range work {
					a := first[key]
					var ref string
					err := guard(func() error {
						var err error
						ref, err = uploadOne(ctx, client, req.PackName, a, req.Look, scale)
						return err
					})
					job.mu.Lock()
					job.Uploaded++
					job.mu.Unlock()
					refsMu.Lock()
					switch {
					case errors.Is(err, errStale):
						stale = true
					case err != nil:
						failures[key] = err.Error()
					default:
						refs[key] = ref
						res.scales[ref] = scale
						if a.Blank {
							req.blankRefs[ref] = true
						}
					}
					refsMu.Unlock()
					if err != nil && !errors.Is(err, errStale) {
						job.logf("Skipped %s: %v", a.Name, err)
					}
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
		if stale {
			return res, errStale
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		for _, u := range urls {
			if why, ok := failures[u]; ok {
				res.skipped = append(res.skipped, fmt.Sprintf("%s: %s", first[u].Name, why))
			}
		}
		for _, a := range req.Assignments {
			if _, ok := refs[uploadKey(a)]; ok && !a.Blank {
				res.applied++
			}
		}
		if len(refs) == 0 {
			return res, errors.New("no badge image could be uploaded, so nothing was changed")
		}
	}
	if len(refs) == 0 && req.StyleSize == 0 && len(req.Positions) == 0 && len(req.BadgeOn) == 0 && len(req.Order) == 0 {
		return res, nil
	}

	stored, etag, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return res, err
	}
	doc, err := mergeDocumentKeeping(stored, req, refs, failedTargets(req, refs))
	if err != nil {
		return res, err
	}
	if len(req.Assignments) == 0 && req.StyleSize > 0 {
		if note := keptArtworkNote(ctx, client, stored, req); note != "" {
			doc.summary += "\n" + note
		}
	}
	if err := guard(func() error { return client.SaveCardOverlays(ctx, doc.encoded, etag) }); err != nil {
		return res, err
	}
	res.summary, res.shown = doc.summary, doc.shown
	return res, nil
}

// keptArtworkNote says, for a profile that sets the size without badge
// images, that the images Silo shows keep the artwork scale they were drawn
// at: the plug-in has no source to redraw them. "" when they already match
// the size, or Silo shows none of this plug-in's.
func keptArtworkNote(ctx context.Context, client *SiloClient, stored string, req ApplyRequest) string {
	want := req.ImageScale
	if want == 0 {
		want = badgekit.MaxImageScale
	}
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return ""
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return ""
	}
	have, n := docImageScale(ctx, client, cfg.Images, doc)
	if n == 0 || have == want {
		return ""
	}
	return fmt.Sprintf("The badge images Silo shows keep their artwork at %.0f%% (this size draws it at %.0f%%) until a profile with badge images is applied again.", have*100, want*100)
}

// failedTargets are the badge values whose new image could not be
// uploaded, including the combined values FillCombined would have given
// that image.
func failedTargets(req ApplyRequest, refs map[string]string) map[string]bool {
	failed := map[string]bool{}
	assigned := map[string]bool{}
	for _, a := range req.Assignments {
		assigned[a.Target] = true
		if _, ok := refs[uploadKey(a)]; !ok {
			failed[a.Target] = true
		}
	}
	if req.FillCombined {
		for _, tg := range badgekit.Targets {
			if len(tg.Parts) > 0 && !assigned[tg.ID()] && failed[tg.Badge+"|"+tg.Parts[0]] {
				failed[tg.ID()] = true
			}
		}
	}
	return failed
}

// uploadOne uploads one badge image: drawn the standard way when the
// profile has a Look (badgekit.RenderBadge), else trimmed and scaled.
func uploadOne(ctx context.Context, client *SiloClient, pack string, a badgekit.Assignment, look *badgekit.Look, scale float64) (string, error) {
	if a.Blank {
		// As it is: no plate, no trimming, so nothing shows.
		return client.UploadImage(ctx, imageNamePrefix+badgekit.BlankName, "blank.png", mediaTypes[".png"], badgekit.BlankPNG)
	}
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
	shown   map[string]bool // the image refs its badge values show
}

// mergeDocumentKeeping applies the uploaded refs, and the style size when
// set, to the stored Poster badges document. Every field it does not touch,
// known or not, is kept as stored, as card-overlays.md asks of every client.
// The badge values in keep (target ids) got no new image: they keep the one
// they have even when the profile replaces a badge's existing images.
func mergeDocumentKeeping(stored string, req ApplyRequest, refs map[string]string, keep map[string]bool) (*mergedDocument, error) {
	doc, err := decodeDocument(stored)
	if err != nil {
		return nil, err
	}
	items := doc["items"].(map[string]any)
	before := valueImageKeys(items, req.blankRefs)

	// target id -> ref
	assigned := map[string]string{}
	for _, a := range req.Assignments {
		if ref, ok := refs[uploadKey(a)]; ok {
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

	// Values a blank hid that the profile no longer hides show Silo's text
	// badge again, and so do, when replacing, those an earlier profile gave
	// an image. A value whose new image failed (keep) waits for it.
	for badge, raw := range items {
		item, _ := raw.(map[string]any)
		vi, _ := item["valueImages"].(map[string]any)
		for key, ref := range vi {
			r, _ := ref.(string)
			if (req.blankRefs[r] || req.ReplaceExisting && req.ownRefs[r]) && assigned[badge+"|"+key] == "" && !keep[badge+"|"+key] {
				delete(vi, key)
			}
		}
	}
	hidden := map[string]bool{} // target ids a blank hides
	for _, a := range req.Assignments {
		if a.Blank && assigned[a.Target] != "" {
			hidden[a.Target] = true
		}
	}

	perBadge := map[string]map[string]string{}
	for id, ref := range assigned {
		tg, _ := badgekit.FindTarget(id)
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
		if existing, ok := item["valueImages"].(map[string]any); ok {
			if !req.ReplaceExisting {
				valueImages = existing
			} else {
				// Replacing: the profile's values whose new image failed
				// keep the old one until a later sync uploads it.
				for id := range keep {
					if tg, ok := badgekit.FindTarget(id); ok && tg.Badge == badge {
						if ref, ok := existing[tg.Key]; ok {
							valueImages[tg.Key] = ref
						}
					}
				}
			}
		}
		keys := make([]string, 0, len(perBadge[badge]))
		nHidden := 0
		for key, ref := range perBadge[badge] {
			valueImages[key] = ref
			if hidden[badge+"|"+key] {
				nHidden++
				continue
			}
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
		line := fmt.Sprintf("  %s: %s", label, strings.Join(keys, ", "))
		if nHidden > 0 {
			line = fmt.Sprintf("  %s: %s (%d more hidden: no image)", label, strings.Join(keys, ", "), nHidden)
			if len(keys) == 0 {
				line = fmt.Sprintf("  %s: %d values hidden (no image)", label, nHidden)
			}
		}
		lines = append(lines, line)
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

	// The profile's on and off switches win over EnableBadges. A badge Silo
	// has no entry for yet gets one in its default place.
	var turned []string
	onBadges := make([]string, 0, len(req.BadgeOn))
	for b := range req.BadgeOn {
		onBadges = append(onBadges, b)
	}
	sort.Strings(onBadges)
	for _, badge := range onBadges {
		if badgekit.BadgeLabels[badge] == "" {
			continue
		}
		on := req.BadgeOn[badge]
		item, ok := items[badge].(map[string]any)
		if !ok {
			pos := badgekit.DefaultPositions[badge]
			if p := req.Positions[badge]; badgekit.RatingPositions[p] {
				pos = p
			}
			item = map[string]any{"enabled": !on, "position": pos}
			items[badge] = item
		}
		if was, _ := item["enabled"].(bool); was != on {
			item["enabled"] = on
			state := "off"
			if on {
				state = "on"
			}
			turned = append(turned, badgekit.BadgeLabels[badge]+" "+state)
		}
	}

	var summary []string
	if len(assigned) > 0 {
		summary = append(summary, fmt.Sprintf("Badge images: %s.", plural(len(assigned)-len(hidden), "badge value")))
		summary = append(summary, lines...)
	}
	if len(moved) > 0 {
		summary = append(summary, "Moved: "+strings.Join(moved, ", ")+".")
	}
	if setOrder(doc, req.Order) {
		summary = append(summary, "Badge order: set as the profile has it.")
	}
	if len(turned) > 0 {
		summary = append(summary, "Turned: "+strings.Join(turned, ", ")+".")
	}
	if req.StyleSize > 0 {
		setStyleSize(doc, req.StyleSize)
		summary = append(summary, sizeLine(req))
	}
	if req.Guard > 0 {
		after := valueImageKeys(items, req.blankRefs)
		removed := 0
		for k := range before {
			if !after[k] {
				removed++
			}
		}
		if len(before) >= guardFrom && float64(removed) > req.Guard*float64(len(before)) {
			return nil, &heldError{removed: removed, total: len(before)}
		}
	}
	encoded, err := encodeDocument(doc)
	if err != nil {
		return nil, err
	}
	return &mergedDocument{encoded: encoded, summary: strings.Join(summary, "\n"), shown: valueImageRefs(doc)}, nil
}

// setOrder writes the profile's order of the badges that share a place, top
// to bottom, into Silo's order list: its badges first, then the ones the
// list had that it does not name, in their order (another client's choices
// stay). It says whether the list changed. An empty order leaves it.
func setOrder(doc map[string]any, order []string) bool {
	if len(order) == 0 {
		return false
	}
	next := []any{}
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] && len(next) < badgekit.MaxOrder {
			seen[id] = true
			next = append(next, id)
		}
	}
	for _, id := range order {
		if badgekit.OrderID(id) {
			add(id)
		}
	}
	old, _ := doc["order"].([]any)
	for _, v := range old {
		if id, ok := v.(string); ok {
			add(id)
		}
	}
	if len(old) == len(next) {
		same := true
		for i := range old {
			if old[i] != next[i] {
				same = false
				break
			}
		}
		if same {
			return false
		}
	}
	doc["order"] = next
	return true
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
	switch {
	case req.ImageScale <= 0 || req.ImageScale >= badgekit.MaxImageScale:
	case len(req.Assignments) > 0:
		line += fmt.Sprintf(" (Silo at %.0f%%, badge artwork drawn at %.0f%%)", req.StyleSize*100, req.ImageScale*100)
	default: // no images drawn now; keptArtworkNote says what the others keep
		line += fmt.Sprintf(" (Silo at %.0f%%)", req.StyleSize*100)
	}
	return line + "."
}

// guardFrom is how many badge images Silo must show for the removal guard
// to count (Apply.Guard).
const guardFrom = 10

// heldError: the removal guard held a sync back.
type heldError struct{ removed, total int }

func (e *heldError) Error() string {
	return fmt.Sprintf("this sync would remove %d of the %d badge images Silo shows", e.removed, e.total)
}

// valueImageKeys are the badge values that show an image, not a blank:
// "badge|value".
func valueImageKeys(items map[string]any, blank map[string]bool) map[string]bool {
	out := map[string]bool{}
	for badge, it := range items {
		item, _ := it.(map[string]any)
		vi, _ := item["valueImages"].(map[string]any)
		for key, ref := range vi {
			if r, ok := ref.(string); ok && r != "" && !blank[r] {
				out[badge+"|"+key] = true
			}
		}
	}
	return out
}
