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
)

// Badgarr sync: the admin pastes a secret sync link from a Badgarr website.
// The plug-in checks it every few minutes and, when the profile changed,
// applies it to Silo's Poster badges with the same code as the Apply button.
// When Badgarr locks the server, the page's pack tools stop changing badges.

const (
	syncStateKey     = "badgarr-sync"
	defaultSyncEvery = 10 * time.Minute
	minSyncEvery     = 2 * time.Minute
	maxSyncBody      = 32 << 20
)

// syncPayload is what a Badgarr sync link answers.
type syncPayload struct {
	Format       int    `json:"format"`
	Badgarr      string `json:"badgarr"`
	URL          string `json:"url"`
	Server       string `json:"server"`
	Locked       bool   `json:"locked"`
	CheckSeconds int    `json:"checkSeconds"`
	Profile      *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"profile"`
	Apply    *ApplyRequest `json:"apply"`
	Revision string        `json:"revision"`
}

// SyncStatus is what the page shows, and what survives a restart.
type SyncStatus struct {
	Linked      bool      `json:"linked"`
	LinkID      string    `json:"linkId,omitempty"` // hash of the link, to notice a new one
	Server      string    `json:"server,omitempty"`
	Profile     string    `json:"profile,omitempty"`
	Locked      bool      `json:"locked"`
	BadgarrURL  string    `json:"badgarrUrl,omitempty"`
	Revision    string    `json:"revision,omitempty"` // last revision applied
	LastCheck   time.Time `json:"lastCheck,omitempty"`
	LastApplied time.Time `json:"lastApplied,omitempty"`
	NextCheck   time.Time `json:"nextCheck,omitempty"`
	OK          bool      `json:"ok"`
	Message     string    `json:"message,omitempty"`
	Running     bool      `json:"running"`
	Job         string    `json:"job,omitempty"`
	Every       int       `json:"every"` // seconds between checks
}

// Syncer runs the checks; one at a time.
type Syncer struct {
	rt     *runtimeServer
	jobs   *jobStore
	store  stateStore
	logger hclog.Logger
	http   *http.Client

	mu     sync.Mutex
	st     SyncStatus
	loaded bool
	kick   chan bool // true forces an apply even when nothing changed
	run    sync.Mutex
}

func newSyncer(rt *runtimeServer, jobs *jobStore, store stateStore, logger hclog.Logger) *Syncer {
	return &Syncer{rt: rt, jobs: jobs, store: store, logger: logger, kick: make(chan bool, 1),
		http: &http.Client{Timeout: 60 * time.Second}}
}

func linkID(link string) string {
	if link == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(link))
	return hex.EncodeToString(sum[:8])
}

// checkLink accepts only a Badgarr sync address.
func checkLink(link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || !strings.Contains(u.Path, "/sync/bgr_") {
		return errors.New("the Badgarr sync link in this plug-in's settings is not a sync link; copy it again from Badgarr › Silo servers")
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

// Status is the current state for the page.
func (s *Syncer) Status(ctx context.Context) SyncStatus {
	s.load(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.Linked = s.rt.badgarrLink() != ""
	if !st.Linked {
		st.Locked = false
	}
	return st
}

// Locked says whether Badgarr manages this server's badges.
func (s *Syncer) Locked(ctx context.Context) bool {
	st := s.Status(ctx)
	return st.Linked && st.Locked
}

func (s *Syncer) load(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		return
	}
	data, ok, err := s.store.Read(ctx, syncStateKey)
	if err != nil {
		return // storage not ready yet; try again later
	}
	s.loaded = true
	if ok {
		_ = json.Unmarshal(data, &s.st)
	}
	s.st.Running, s.st.Job = false, ""
}

func (s *Syncer) save(ctx context.Context) {
	s.mu.Lock()
	data, _ := json.Marshal(s.st)
	s.mu.Unlock()
	if err := s.store.Write(ctx, syncStateKey, data); err != nil {
		s.logger.Warn("badgarr sync state not saved", "error", err)
	}
}

func (s *Syncer) update(fn func(st *SyncStatus)) {
	s.mu.Lock()
	fn(&s.st)
	s.mu.Unlock()
}

// Run checks the link every minute, sooner when kicked; it never returns.
func (s *Syncer) Run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		force := false
		select {
		case <-ctx.Done():
			return
		case force = <-s.kick:
		case <-tick.C:
			st := s.Status(ctx)
			if !st.Linked || time.Now().Before(st.NextCheck) {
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
	link := s.rt.badgarrLink()
	if link == "" {
		s.update(func(st *SyncStatus) { st.Linked, st.Locked, st.Message, st.OK = false, false, "", false })
		return
	}
	every := defaultSyncEvery
	s.update(func(st *SyncStatus) {
		if st.LinkID != linkID(link) { // a new link: start over
			*st = SyncStatus{LinkID: linkID(link)}
		}
		st.Linked, st.Running = true, true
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

	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	s.mu.Lock()
	applied := s.st.Revision
	s.mu.Unlock()
	if force {
		applied = ""
	}
	p, err := s.fetch(cctx, link, applied)
	if errors.Is(err, errNotModified) {
		finish(true, "Up to date with Badgarr.")
		return
	}
	if err != nil {
		finish(false, err.Error())
		return
	}
	if p.CheckSeconds > 0 {
		every = time.Duration(p.CheckSeconds) * time.Second
		if every < minSyncEvery {
			every = minSyncEvery
		}
	}
	s.update(func(st *SyncStatus) {
		st.Server, st.Locked, st.BadgarrURL, st.Every = p.Server, p.Locked, p.URL, int(every/time.Second)
		st.Profile = ""
		if p.Profile != nil {
			st.Profile = p.Profile.Name
		}
	})
	if p.Revision != "" && p.Revision == applied {
		finish(true, "Up to date with Badgarr.")
		return
	}
	if p.Apply == nil {
		s.update(func(st *SyncStatus) { st.Revision = p.Revision })
		msg := "Badgarr has no profile chosen for this server, so the badges are left as they are."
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

func (s *Syncer) fetch(ctx context.Context, link, revision string) (*syncPayload, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "silo-plugin-badgarr/"+s.rt.manifest.GetVersion())
	if revision != "" {
		req.Header.Set("If-None-Match", `"`+revision+`"`)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach Badgarr: %v", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified:
		return nil, errNotModified
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("Badgarr does not know this sync link (it was replaced or the server was removed). Copy a new link from Badgarr › Silo servers")
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("Badgarr asked the plug-in to slow down; it tries again later")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("Badgarr answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSyncBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSyncBody {
		return nil, errors.New("Badgarr's answer is larger than 32 MiB")
	}
	var p syncPayload
	if err := json.Unmarshal(data, &p); err != nil || p.Format != 1 {
		return nil, errors.New("the sync link did not answer like Badgarr; check the link")
	}
	return &p, nil
}

// apply runs the profile through the Apply pipeline and clears the images
// it no longer uses, so Silo's 256-image library does not fill up.
func (s *Syncer) apply(ctx context.Context, p *syncPayload) (bool, string, int) {
	client := s.rt.siloClient(ctx)
	if client.APIKey == "" {
		return false, "Add an administrator API key in this plug-in's settings so it can change Silo's badges.", 0
	}
	if s.jobs.running() {
		s.update(func(st *SyncStatus) { st.NextCheck = time.Now().Add(time.Minute) })
		return false, "Another badge job is running; the plug-in tries again in a minute.", 0
	}
	req := *p.Apply
	if strings.TrimSpace(req.PackName) == "" {
		req.PackName = "Badgarr"
	}
	if len(req.Assignments) == 0 {
		return true, "The profile gives no Silo badge value an image; nothing to change.", 0
	}
	if err := req.validate(); err != nil {
		return false, "Badgarr's profile cannot be applied: " + err.Error(), 0
	}
	actx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	if scale, err := currentImageScale(actx, client); err == nil && scale > 0 {
		req.ImageScale = scale
	}
	job := &Job{ID: newJobID(), State: "running", Started: time.Now(), Log: []string{}}
	s.jobs.add(job)
	s.update(func(st *SyncStatus) { st.Job = job.ID })
	runApply(actx, client, req, job, nil)

	job.mu.Lock()
	state, summary, failure := job.State, job.Summary, job.Error
	skipped := 0
	for _, l := range job.Log {
		if strings.HasPrefix(l, "Skipped") {
			skipped++
		}
	}
	notes := strings.Join(job.Log, "\n")
	job.mu.Unlock()
	if state != "done" {
		return false, "Applying the profile failed: " + failure, 0
	}
	msg := fmt.Sprintf("Applied \"%s\". %s", req.PackName, summary)
	if skipped > 0 {
		msg += fmt.Sprintf("\n%d badge image(s) could not be used:\n%s", skipped, notes)
	}
	// A locked server's badges come only from Badgarr, so images no badge
	// shows any more are removed; Silo's library holds at most 256.
	if refs, err := UnusedImages(actx, client); p.Locked && err == nil && len(refs) > 0 {
		if out, err := DeleteImages(actx, client, refs); err == nil {
			msg += "\nCleared old images: " + out
		}
	}
	s.logger.Info("badgarr profile applied", "profile", req.PackName, "assignments", len(req.Assignments))
	return true, msg, len(req.Assignments)
}

// report tells Badgarr how the sync went; failures are only logged.
func (s *Syncer) report(ctx context.Context, link string, ok bool, msg, revision string, applied int) {
	body, _ := json.Marshal(map[string]any{"ok": ok, "message": msg, "revision": revision, "applied": applied, "plugin": s.rt.manifest.GetVersion()})
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, strings.TrimRight(link, "/")+"/report", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		s.logger.Warn("badgarr report failed", "error", err)
		return
	}
	resp.Body.Close()
}
