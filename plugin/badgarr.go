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
	"net"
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
// Silo's Poster badges. The link is the BadgARR key in the settings, or
// else the one pairing collected (stored in instance state).

const (
	defaultSyncEvery = 10 * time.Minute
	minSyncEvery     = time.Minute
	maxSyncBody      = 32 << 20
)

// Where the link comes from, as Status reports it.
const (
	sourceSettings = "settings" // the BadgARR key in the settings
	sourcePaired   = "paired"
)

// SyncStatus is the last sync, kept in instance state across restarts.
type SyncStatus struct {
	LinkID     string `json:"linkId,omitempty"` // hash of the link, to notice a new one
	Server     string `json:"server,omitempty"`
	Profile    string `json:"profile,omitempty"`
	Locked     bool   `json:"locked"`
	BadgarrURL string `json:"badgarrUrl,omitempty"`
	Revision   string `json:"revision,omitempty"` // last revision applied
	// Failed is the revision whose last apply did not fully succeed: it is
	// applied again even though the website reports no change. After badge
	// images could not be uploaded, that waits until RetryAt (backing off
	// with Retries), so a broken image does not re-upload the whole profile
	// at every check.
	Failed      string    `json:"failed,omitempty"`
	Retries     int       `json:"retries,omitempty"`
	RetryAt     time.Time `json:"retryAt,omitzero"`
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
	// Warning is a problem with the link itself that does not stop the
	// sync, such as a plain-http address; "" when none.
	Warning string     `json:"warning"`
	Pair    *PairState `json:"pair"`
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
	kick        chan struct{} // wakes Run for a check now
	kickForce   bool          // the next kicked check applies even when nothing changed
	run         sync.Mutex

	// collect reads poster samples from Silo (nil: none are sent).
	collect  func(context.Context, *SiloClient) ([]badgekit.Sample, error)
	sampling bool
}

func newSyncer(rt *runtimeServer, jobs *jobStore, store stateStore, logger hclog.Logger) *Syncer {
	return &Syncer{rt: rt, jobs: jobs, store: store, logger: logger, kick: make(chan struct{}, 1),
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
		return errors.New("the BadgARR key or link is not one BadgARR made; copy the key again from BadgARR › Silo servers, or pair instead")
	}
	return nil
}

// Kick asks for a check now; force applies the profile even when nothing
// changed. Kicks coalesce, and a forced one is never lost to a plain one
// that is already waiting.
func (s *Syncer) Kick(force bool) {
	if force {
		s.mu.Lock()
		s.kickForce = true
		s.mu.Unlock()
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// takeKick returns whether the kicked check is forced, and clears it.
func (s *Syncer) takeKick() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	force := s.kickForce
	s.kickForce = false
	return force
}

// insecureLink reports whether a BadgARR link travels unencrypted beyond
// this machine: plain http to a host that is not loopback.
func insecureLink(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return false
	}
	return true
}

const plainHTTPWarning = "Your BadgARR address uses plain http, so your sync link and your library's titles travel unencrypted. Put BadgARR behind HTTPS (see “On the internet” in BadgARR's README)."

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
	if l := s.rt.settingsLink(); l != "" {
		return l, sourceSettings
	}
	s.load(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paired != nil && s.paired.Link != "" {
		return s.paired.Link, sourcePaired
	}
	return "", ""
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

// errLinkInSettings refuses to unpair while the BadgARR key is set.
var errLinkInSettings = errors.New("this server uses the BadgARR key in the plug-in's settings; clear it there to disconnect")

// Unlink forgets the paired link and the sync status that came with it.
func (s *Syncer) Unlink(ctx context.Context) error {
	if s.rt.settingsLink() != "" {
		return errLinkInSettings
	}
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
	if insecureLink(link) {
		out.Warning = plainHTTPWarning
	}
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
		case <-s.kick:
			force = s.takeKick()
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

	// waitRetry ends a check that found the profile unchanged while a
	// failed apply waits for its retry: the failure stays shown.
	waitRetry := func() {
		s.update(func(st *SyncStatus) {
			st.OK, st.Running, st.LastCheck = false, false, time.Now()
			st.NextCheck = time.Now().Add(every)
		})
		s.save(ctx)
	}

	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// sent is the revision the website may answer "not modified" to: the
	// one applied, or while a failed apply waits for its retry the one
	// that failed. A failed apply that is due is fetched and applied again.
	s.mu.Lock()
	sent, failed, retryAt := s.st.Revision, s.st.Failed, s.st.RetryAt
	s.mu.Unlock()
	waiting := false
	switch {
	case force:
		sent = ""
	case failed != "" && time.Now().Before(retryAt):
		sent, waiting = failed, true
	case failed != "":
		sent = ""
	}
	p, err := s.fetch(cctx, link, source, sent)
	if errors.Is(err, errNotModified) {
		if waiting {
			waitRetry()
			return
		}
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
	if p.Revision != "" && p.Revision == sent {
		if waiting {
			waitRetry()
			return
		}
		finish(true, "Up to date.")
		return
	}
	if p.Apply == nil {
		s.update(func(st *SyncStatus) {
			st.Revision = p.Revision
			st.Failed, st.Retries, st.RetryAt = "", 0, time.Time{}
		})
		msg := "BadgARR has no profile chosen for this server, so the badges are left as they are."
		finish(true, msg)
		s.report(ctx, link, true, msg, p.Revision, 0)
		return
	}

	out := s.apply(ctx, p)
	s.update(func(st *SyncStatus) {
		switch {
		case out.ok:
			st.Revision, st.LastApplied = p.Revision, time.Now()
			st.Failed, st.Retries, st.RetryAt = "", 0, time.Time{}
		case out.backoff:
			if st.Failed != p.Revision {
				st.Retries = 0
			}
			st.Failed, st.Retries = p.Revision, st.Retries+1
			st.RetryAt = time.Now().Add(retryDelay(st.Retries))
		default:
			// A failure that changed nothing heavy: try again at the next check.
			st.Failed, st.Retries, st.RetryAt = p.Revision, 0, time.Time{}
		}
	})
	finish(out.ok, out.msg)
	s.report(ctx, link, out.ok, out.msg, p.Revision, out.applied)
}

// retryDelay is how long a profile whose badge images could not all be
// uploaded waits before the n-th retry: from one minute, doubling, to at
// most half an hour. A change to the profile is applied at once.
func retryDelay(n int) time.Duration {
	d := time.Minute
	for i := 1; i < n && d < 30*time.Minute; i++ {
		d *= 2
	}
	return min(d, 30*time.Minute)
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
	case resp.StatusCode == http.StatusNotFound && source == sourceSettings:
		return nil, errors.New("BadgARR does not know the BadgARR key in the plug-in's settings (it was replaced or the server was removed). Copy the server's key again from BadgARR › Silo servers")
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

// applyOutcome is how applying a profile went.
type applyOutcome struct {
	ok      bool
	msg     string
	applied int // assignments whose image Silo now shows
	// backoff: badge images could not be uploaded, so the retry waits
	// (retryDelay) instead of uploading the whole profile at every check.
	backoff bool
}

// retryNote ends the message of an apply that will be retried.
const retryNote = "The plug-in tries again by itself; press Sync now to try at once."

// apply runs the profile: badge images, size and places in one write, then
// the rating badges, then (on a locked server) the images no badge uses any
// more, so Silo's 256-image library does not fill up. It is ok only when
// every part went through: a badge image that could not be uploaded leaves
// the profile to be applied again.
func (s *Syncer) apply(ctx context.Context, p *badgekit.SyncPayload) applyOutcome {
	client := s.rt.siloClient(ctx)
	if !client.HasCredentials() {
		return applyOutcome{msg: "The plug-in is not connected to Silo, so it cannot change Silo's badges. Press Connect to Silo on the plug-in page."}
	}
	if s.jobs.running() {
		s.update(func(st *SyncStatus) { st.NextCheck = time.Now().Add(time.Minute) })
		return applyOutcome{msg: "Another badge job is running; the plug-in tries again in a minute."}
	}
	req := ApplyRequest{Apply: *p.Apply}
	if strings.TrimSpace(req.PackName) == "" {
		req.PackName = "BadgARR"
	}
	if len(req.Assignments) == 0 && req.BadgeSize == 0 && req.Ratings == nil && len(req.Positions) == 0 {
		return applyOutcome{ok: true, msg: "The profile gives no Silo badge value an image and leaves the size, places and rating badges as they are; nothing to change."}
	}
	if err := req.validate(); err != nil {
		return applyOutcome{msg: "BadgARR's profile cannot be applied: " + err.Error()}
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
	var res applyResult
	// skippedText lists the badge images that could not be uploaded.
	skippedText := func() string {
		return fmt.Sprintf("%s could not be uploaded, so the badge values they were for keep the image they had:\n%s",
			plural(len(res.skipped), "badge image"), strings.Join(res.skipped, "\n"))
	}
	fail := func(prefix string, err error) applyOutcome {
		job.end("failed", "", err)
		msg := prefix + err.Error()
		if len(res.skipped) > 0 {
			msg += "\n" + skippedText() + "\n" + retryNote
		}
		return applyOutcome{msg: msg, applied: res.applied, backoff: len(res.skipped) > 0}
	}

	var parts []string
	res, err := runApply(actx, client, req, job)
	if err != nil {
		return fail("Applying the profile failed: ", err)
	}
	if res.summary != "" {
		parts = append(parts, res.summary)
	}
	if req.Ratings != nil {
		job.logf("Saving the rating badges…")
		msg, err := SaveRatings(actx, client, req.Ratings)
		if err != nil {
			prefix := "Saving the rating badges failed: "
			if res.summary != "" {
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
	if len(res.skipped) > 0 {
		msg := fmt.Sprintf("Applied \"%s\" in part: %s", req.PackName, skippedText())
		if len(parts) > 0 {
			msg += "\n" + strings.Join(parts, "\n")
		}
		msg += "\n" + retryNote
		job.end("failed", msg, fmt.Errorf("%s could not be uploaded", plural(len(res.skipped), "badge image")))
		s.logger.Warn("badgarr profile applied in part", "profile", req.PackName, "skipped", len(res.skipped))
		return applyOutcome{msg: msg, applied: res.applied, backoff: true}
	}
	msg := fmt.Sprintf("Applied \"%s\".", req.PackName)
	if len(parts) > 0 {
		msg += "\n" + strings.Join(parts, "\n")
	}
	job.end("done", msg, nil)
	s.logger.Info("badgarr profile applied", "profile", req.PackName, "assignments", len(req.Assignments), "size", req.BadgeSize, "ratings", req.Ratings != nil)
	return applyOutcome{ok: true, msg: msg, applied: res.applied}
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
