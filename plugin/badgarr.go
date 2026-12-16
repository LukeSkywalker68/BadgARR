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
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// BadgARR sync (docs/connect.md §3): the plug-in checks its secret sync
// link every few minutes and, when the profile changed, applies it to
// Silo's Poster badges. The link comes from pairing (stored in instance
// state).

const (
	defaultSyncEvery = 10 * time.Minute
	minSyncEvery     = time.Minute
	maxSyncBody      = 32 << 20
)

// sourcePaired is where the link comes from, as Status reports it.
const sourcePaired = "paired"

// SyncStatus is the last sync, kept in instance state across restarts.
type SyncStatus struct {
	LinkID      string    `json:"linkId,omitempty"` // hash of the link, to notice a new one
	Server      string    `json:"server,omitempty"`
	Profile     string    `json:"profile,omitempty"`
	Locked      bool      `json:"locked"`
	BadgarrURL  string    `json:"badgarrUrl,omitempty"`
	Revision    string    `json:"revision,omitempty"` // last revision applied
	LastCheck   time.Time `json:"lastCheck,omitzero"`
	LastApplied time.Time `json:"lastApplied,omitzero"`
	NextCheck   time.Time `json:"nextCheck,omitzero"`
	OK          bool      `json:"ok"`
	Message     string    `json:"message,omitempty"`
	Running     bool      `json:"running"`
	Job         string    `json:"job,omitempty"`
	Every       int       `json:"every"` // seconds between checks
	// SamplesSent is when poster samples last went to BadgARR.
	SamplesSent time.Time `json:"samplesSent,omitzero"`
}

// BadgarrStatus is Status.badgarr (docs/connect.md).
type BadgarrStatus struct {
	Linked      bool       `json:"linked"`
	Source      string     `json:"source"`
	Server      string     `json:"server"`
	Profile     string     `json:"profile"`
	Locked      bool       `json:"locked"`
	BadgarrURL  string     `json:"badgarrUrl"`
	Revision    string     `json:"revision"`
	LastCheck   *time.Time `json:"lastCheck"`
	LastApplied *time.Time `json:"lastApplied"`
	NextCheck   *time.Time `json:"nextCheck"`
	OK          bool       `json:"ok"`
	Message     string     `json:"message"`
	Running     bool       `json:"running"`
	Job         string     `json:"job"`
	Every       int        `json:"every"`
	Pair        *PairState `json:"pair"`
}

// pairedLink is the sync link pairing collected from the website.
type pairedLink struct {
	Link    string    `json:"link"`
	URL     string    `json:"url"` // the website's address
	Server  string    `json:"server,omitempty"`
	Profile string    `json:"profile,omitempty"`
	Paired  time.Time `json:"paired,omitzero"`
}

// Syncer runs the checks; one at a time.
type Syncer struct {
	rt     *runtimeServer
	jobs   *jobStore
	store  stateStore
	logger hclog.Logger
	http   *http.Client

	mu          sync.Mutex
	st          SyncStatus
	paired      *pairedLink
	pairedDirty bool // paired is not saved yet
	loaded      bool
	kick        chan bool // true forces an apply even when nothing changed
	run         sync.Mutex

	// collect reads poster samples from Silo (nil: none are sent).
	collect  func(context.Context, *SiloClient) ([]badgekit.Sample, error)
	sampling bool
}

func newSyncer(rt *runtimeServer, jobs *jobStore, store stateStore, logger hclog.Logger) *Syncer {
	return &Syncer{rt: rt, jobs: jobs, store: store, logger: logger, kick: make(chan bool, 1),
		http: &http.Client{Timeout: 60 * time.Second}, collect: CollectSamples}
}

func linkID(link string) string {
	if link == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(link))
	return hex.EncodeToString(sum[:8])
}

// checkLink accepts only a BadgARR sync address.
func checkLink(link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || !strings.Contains(u.Path, "/sync/"+badgekit.SyncTokenPrefix) {
		return errors.New("the plug-in's link is not a BadgARR sync link; unpair, then pair with BadgARR again")
	}
	return nil
}

// Kick asks for a check now.
func (s *Syncer) Kick(force bool) {
	select {
	case s.kick <- force:
	default:
	}
}

func (s *Syncer) load(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		return
	}
	var st SyncStatus
	found, err := readJSON(ctx, s.store, syncStateKey, &st)
	if err != nil {
		return // storage not ready yet; try again later
	}
	var p pairedLink
	foundLink, err := readJSON(ctx, s.store, pairedLinkKey, &p)
	if err != nil {
		return
	}
	s.loaded = true
	if found {
		s.st = st
		s.st.Running, s.st.Job = false, "" // jobs do not survive a restart
	}
	if foundLink && p.Link != "" && s.paired == nil {
		s.paired = &p
	}
}

// link is the sync link in use and where it comes from.
func (s *Syncer) link(ctx context.Context) (string, string) {
	s.load(ctx)
	s.adoptLegacy(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paired != nil && s.paired.Link != "" {
		return s.paired.Link, sourcePaired
	}
	return "", ""
}

// adoptLegacy turns a sync link an older version kept in the settings into
// the paired link, once: after Unpair it is not taken back.
func (s *Syncer) adoptLegacy(ctx context.Context) {
	legacy := s.rt.legacyLink()
	if legacy == "" || checkLink(legacy) != nil {
		return
	}
	s.mu.Lock()
	have := s.paired != nil && s.paired.Link != ""
	s.mu.Unlock()
	if have {
		return
	}
	done, _, err := s.store.Read(ctx, legacyLinkKey)
	if err != nil || string(done) == linkID(legacy) {
		return
	}
	if err := s.store.Write(ctx, legacyLinkKey, []byte(linkID(legacy))); err != nil {
		return
	}
	u, _ := url.Parse(legacy)
	_ = s.SetPaired(ctx, pairedLink{Link: legacy, URL: u.Scheme + "://" + u.Host, Paired: time.Now()})
	s.logger.Info("the sync link from the settings is now the paired link")
}

// SetPaired keeps the link pairing collected. It is kept in memory even
// when saving fails (the website hands a link out only once); saving is
// tried again at every sync.
func (s *Syncer) SetPaired(ctx context.Context, p pairedLink) error {
	s.load(ctx)
	s.mu.Lock()
	s.paired = &p
	s.pairedDirty = true
	s.mu.Unlock()
	return s.savePaired(ctx)
}

func (s *Syncer) savePaired(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pairedDirty {
		return nil
	}
	var err error
	if s.paired == nil {
		err = forget(ctx, s.store, pairedLinkKey)
	} else {
		err = writeJSON(ctx, s.store, pairedLinkKey, s.paired)
	}
	if err != nil {
		s.logger.Warn("paired link not saved", "error", err)
		return err
	}
	s.pairedDirty = false
	return nil
}

// Unlink forgets the paired link and the sync status that came with it.
func (s *Syncer) Unlink(ctx context.Context) error {
	s.load(ctx)
	s.mu.Lock()
	s.paired = nil
	s.pairedDirty = true
	running, job := s.st.Running, s.st.Job
	s.st = SyncStatus{Running: running, Job: job}
	s.mu.Unlock()
	if err := s.savePaired(ctx); err != nil {
		return fmt.Errorf("the link could not be removed from Silo's storage: %w", err)
	}
	s.save(ctx)
	return nil
}

func optTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// Status is Status.badgarr without the pairing.
func (s *Syncer) Status(ctx context.Context) BadgarrStatus {
	link, source := s.link(ctx)
	s.mu.Lock()
	st := s.st
	var paired pairedLink
	if s.paired != nil {
		paired = *s.paired
	}
	s.mu.Unlock()
	out := BadgarrStatus{Running: st.Running, Job: st.Job, Every: st.Every}
	if out.Every == 0 {
		out.Every = int(defaultSyncEvery / time.Second)
	}
	if link == "" {
		out.Message = "Not paired with BadgARR yet."
		return out
	}
	out.Linked, out.Source = true, source
	if st.LinkID == linkID(link) {
		out.Server, out.Profile, out.Locked, out.BadgarrURL, out.Revision = st.Server, st.Profile, st.Locked, st.BadgarrURL, st.Revision
		out.LastCheck, out.LastApplied, out.NextCheck = optTime(st.LastCheck), optTime(st.LastApplied), optTime(st.NextCheck)
		out.OK, out.Message = st.OK, st.Message
	} else {
		out.Message = "Not checked yet."
	}
	if source == sourcePaired {
		if out.Server == "" {
			out.Server = paired.Server
		}
		if out.Profile == "" {
			out.Profile = paired.Profile
		}
		if out.BadgarrURL == "" {
			out.BadgarrURL = paired.URL
		}
	}
	return out
}

func (s *Syncer) save(ctx context.Context) {
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	if err := writeJSON(ctx, s.store, syncStateKey, st); err != nil {
		s.logger.Warn("badgarr sync state not saved", "error", err)
	}
}

func (s *Syncer) update(fn func(st *SyncStatus)) {
	s.mu.Lock()
	fn(&s.st)
	s.mu.Unlock()
}

// Run checks the link when its next check is due (it looks every 15
// seconds), sooner when kicked; it returns when ctx ends.
func (s *Syncer) Run(ctx context.Context) {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		force := false
		select {
		case <-ctx.Done():
			return
		case force = <-s.kick:
		case <-tick.C:
			link, _ := s.link(ctx)
			s.mu.Lock()
			next := s.st.NextCheck
			s.mu.Unlock()
			if link == "" || time.Now().Before(next) {
				continue
			}
		}
		s.SyncOnce(ctx, force)
	}
}

// SyncOnce checks the link and applies the profile when it changed (or
// when force is set).
func (s *Syncer) SyncOnce(ctx context.Context, force bool) {
	s.run.Lock()
	defer s.run.Unlock()
	s.load(ctx)
	_ = s.savePaired(ctx)
	link, source := s.link(ctx)
	if link == "" {
		s.update(func(st *SyncStatus) { st.Locked, st.Message, st.OK = false, "", false })
		return
	}
	every := defaultSyncEvery
	s.update(func(st *SyncStatus) {
		if st.LinkID != linkID(link) { // a new link: start over
			*st = SyncStatus{LinkID: linkID(link), Job: st.Job}
		}
		st.Running = true
		if st.Every > 0 {
			every = time.Duration(st.Every) * time.Second
		}
	})
	finish := func(ok bool, msg string) {
		s.update(func(st *SyncStatus) {
			st.OK, st.Message, st.Running, st.LastCheck = ok, msg, false, time.Now()
			st.NextCheck = time.Now().Add(every)
		})
		s.save(ctx)
	}
	if err := checkLink(link); err != nil {
		finish(false, err.Error())
		return
	}
	// After a good check, BadgARR gets fresh poster samples now and then.
	defer s.maybeSamples(link, force)

	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	s.mu.Lock()
	applied := s.st.Revision
	s.mu.Unlock()
	if force {
		applied = ""
	}
	p, err := s.fetch(cctx, link, source, applied)
	if errors.Is(err, errNotModified) {
		finish(true, "Up to date.")
		return
	}
	if err != nil {
		finish(false, err.Error())
		return
	}
	if p.CheckSeconds > 0 {
		every = max(time.Duration(p.CheckSeconds)*time.Second, minSyncEvery)
	}
	s.update(func(st *SyncStatus) {
		st.Server, st.Locked, st.BadgarrURL, st.Every = p.Server, p.Locked, p.URL, int(every/time.Second)
		st.Profile = ""
		if p.Profile != nil {
			st.Profile = p.Profile.Name
		}
	})
	if p.Revision != "" && p.Revision == applied {
		finish(true, "Up to date.")
		return
	}
	if p.Apply == nil {
		s.update(func(st *SyncStatus) { st.Revision = p.Revision })
		msg := "BadgARR has no profile chosen for this server, so the badges are left as they are."
		finish(true, msg)
		s.report(ctx, link, true, msg, p.Revision, 0)
		return
	}

	ok, msg, n := s.apply(ctx, p)
	if ok {
		s.update(func(st *SyncStatus) { st.Revision, st.LastApplied = p.Revision, time.Now() })
	}
	finish(ok, msg)
	s.report(ctx, link, ok, msg, p.Revision, n)
}

var errNotModified = errors.New("not modified")

func (s *Syncer) fetch(ctx context.Context, link, source, revision string) (*badgekit.SyncPayload, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if revision != "" {
		req.Header.Set("If-None-Match", `"`+revision+`"`)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach BadgARR: %v", netErr(err)) // without the link, a secret
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified:
		return nil, errNotModified
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("BadgARR no longer knows this plug-in's link (it was replaced or the server was removed on the website). Unpair, then pair again")
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("BadgARR asked the plug-in to slow down; it tries again later")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("BadgARR answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSyncBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSyncBody {
		return nil, errors.New("BadgARR's answer is larger than 32 MiB")
	}
	var p badgekit.SyncPayload
	if err := json.Unmarshal(data, &p); err != nil || p.Format < 1 {
		return nil, errors.New("the sync link did not answer like BadgARR; check the link")
	}
	if p.Format > badgekit.SyncFormat {
		return nil, errors.New("this BadgARR website is newer than the plug-in; update the plug-in in Silo (Admin › Plugins)")
	}
	return &p, nil
}

// apply runs the profile: badge images and size in one write, then the
// rating badges, then (on a locked server) the images no badge uses any
// more, so Silo's 256-image library does not fill up.
func (s *Syncer) apply(ctx context.Context, p *badgekit.SyncPayload) (bool, string, int) {
	client := s.rt.siloClient(ctx)
	if !client.HasCredentials() {
		return false, "The plug-in is not connected to Silo, so it cannot change Silo's badges. Press Connect to Silo on the plug-in page.", 0
	}
	if s.jobs.running() {
		s.update(func(st *SyncStatus) { st.NextCheck = time.Now().Add(time.Minute) })
		return false, "Another badge job is running; the plug-in tries again in a minute.", 0
	}
	req := ApplyRequest{Apply: *p.Apply}
	if strings.TrimSpace(req.PackName) == "" {
		req.PackName = "BadgARR"
	}
	if len(req.Assignments) == 0 && req.BadgeSize == 0 && req.Ratings == nil {
		return true, "The profile gives no Silo badge value an image and leaves the size and rating badges as they are; nothing to change.", 0
	}
	if err := req.validate(); err != nil {
		return false, "BadgARR's profile cannot be applied: " + err.Error(), 0
	}
	actx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	if req.BadgeSize > 0 {
		req.StyleSize, req.ImageScale = badgekit.SizeFor(req.BadgeSize)
	} else if len(req.Assignments) > 0 {
		if scale, err := currentImageScale(actx, client); err == nil && scale > 0 {
			req.ImageScale = scale
		}
	}
	job := newJob()
	s.jobs.add(job)
	s.update(func(st *SyncStatus) { st.Job = job.ID })
	fail := func(prefix string, err error) (bool, string, int) {
		job.end("failed", "", err)
		return false, prefix + err.Error(), 0
	}

	var parts []string
	summary, err := runApply(actx, client, req, job)
	if err != nil {
		return fail("Applying the profile failed: ", err)
	}
	if summary != "" {
		parts = append(parts, summary)
	}
	job.mu.Lock()
	var skipped []string
	for _, l := range job.Log {
		if strings.HasPrefix(l, "Skipped") {
			skipped = append(skipped, l)
		}
	}
	job.mu.Unlock()
	if len(skipped) > 0 {
		parts = append(parts, fmt.Sprintf("%s could not be used:\n%s", plural(len(skipped), "badge image"), strings.Join(skipped, "\n")))
	}
	if req.Ratings != nil {
		job.logf("Saving the rating badges…")
		msg, err := SaveRatings(actx, client, req.Ratings)
		if err != nil {
			prefix := "Saving the rating badges failed: "
			if summary != "" {
				prefix = "The badge images were applied, but saving the rating badges failed: "
			}
			return fail(prefix, err)
		}
		parts = append(parts, msg)
	}
	// A locked server's badges come only from BadgARR, so images no badge
	// shows any more are removed; Silo's library holds at most 256.
	if p.Locked {
		if refs, err := UnusedImages(actx, client); err == nil && len(refs) > 0 {
			if out, err := DeleteImages(actx, client, refs); err == nil {
				parts = append(parts, "Cleared old images: "+out)
			} else {
				s.logger.Warn("clearing unused badge images failed", "error", err)
			}
		}
	}
	msg := fmt.Sprintf("Applied \"%s\".", req.PackName)
	if len(parts) > 0 {
		msg += "\n" + strings.Join(parts, "\n")
	}
	job.end("done", msg, nil)
	s.logger.Info("badgarr profile applied", "profile", req.PackName, "assignments", len(req.Assignments), "size", req.BadgeSize, "ratings", req.Ratings != nil)
	return true, msg, len(req.Assignments)
}

// report tells BadgARR how the sync went; failures are only logged.
func (s *Syncer) report(ctx context.Context, link string, ok bool, msg, revision string, applied int) {
	body, _ := json.Marshal(badgekit.SyncReport{OK: ok, Message: msg, Revision: revision, Applied: applied, Plugin: s.rt.manifest.GetVersion(), At: time.Now().UTC()})
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, strings.TrimRight(link, "/")+"/report", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		s.logger.Warn("badgarr report failed", "error", err)
		return
	}
	resp.Body.Close()
}
