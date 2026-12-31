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
	"net/netip"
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
	// LibrarySent is when library values first went with them: a plug-in
	// updated to send them does so at its next good check.
	LibrarySent time.Time `json:"librarySent,omitzero"`
	// StyleSent is the same for the poster badge style.
	StyleSent time.Time `json:"styleSent,omitzero"`
	// Answered is set once the website answered a check of this link, so
	// its profile (or none) replaces the one pairing named.
	Answered bool `json:"answered,omitempty"`
	// PendingReport is a report the website has not taken yet; every
	// check sends it again until it does or a newer report replaces it.
	PendingReport *badgekit.SyncReport `json:"pendingReport,omitempty"`
}

// BadgarrStatus is Status.badgarr (docs/connect.md).
type BadgarrStatus struct {
	Linked      bool       `json:"linked"`
	Source      string     `json:"source"`
	Server      string     `json:"server"`
	Profile     string     `json:"profile"`
	Locked      bool       `json:"locked"`
	BadgarrURL  string     `json:"badgarrUrl"`  // to open it; none when only its public IP address is known
	BadgarrName string     `json:"badgarrName"` // as the page shows it, never an IP address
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
	// gen counts link changes (Unlink, a new pairing): a check started
	// under an older one writes nothing more (fence). stopRun cancels the
	// running check's work; writing is held (read) by each write a check
	// makes, so Unlink can wait for one under way.
	gen         uint64
	stopRun     context.CancelFunc
	stopSamples context.CancelFunc // the sample job's, while one runs
	writing     sync.RWMutex

	// collect reads poster samples from Silo (nil: none are sent).
	collect func(context.Context, *SiloClient) ([]badgekit.Sample, error)
	// library reads the library values sent with them (nil: none).
	library func(context.Context, *SiloClient) map[string][]badgekit.LibraryValue
	// style reads the poster badge style sent with them (nil: none).
	style    func(context.Context, *SiloClient) *badgekit.PosterStyle
	sampling bool

	// logs are the plug-in's recent log lines (nil: none are sent);
	// logsMark is how far they were sent, logsNext when to send next.
	logs        *badgekit.LogRing
	logsMark    uint64
	logsNext    time.Time
	sendingLogs bool
}

func newSyncer(rt *runtimeServer, jobs *jobStore, store stateStore, logger hclog.Logger) *Syncer {
	return &Syncer{rt: rt, jobs: jobs, store: store, logger: logger, kick: make(chan struct{}, 1),
		http: &http.Client{Timeout: 60 * time.Second}, collect: CollectSamples, library: CollectLibrary, style: ReadPosterStyle}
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
		return errors.New("the BadgARR key or link is not one BadgARR made; copy the key again from BadgARR › Settings › Connections, or pair instead")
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
	// A link Unlink forgot in memory stays forgotten while saving that
	// is still being retried.
	if foundLink && p.Link != "" && s.paired == nil && !s.pairedDirty {
		s.paired = &p
	}
	var scales map[string]float64
	if found, err := readJSON(ctx, s.store, scalesKey, &scales); err == nil && found {
		recordScales(scales)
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
	replaces := s.rt.settingsLink() == "" // the BadgARR key in the settings wins
	s.mu.Lock()
	s.paired = &p
	s.pairedDirty = true
	var stop context.CancelFunc
	var stopSamples context.CancelFunc
	if replaces {
		s.gen++ // a check of the link this one replaces stops
		stop, stopSamples = s.stopRun, s.stopSamples
	}
	s.mu.Unlock()
	if replaces {
		s.halt(stop, stopSamples)
	}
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
	s.gen++ // the running check, if any, writes nothing more
	stop, stopSamples := s.stopRun, s.stopSamples
	s.st = SyncStatus{}
	s.mu.Unlock()
	s.halt(stop, stopSamples)
	if err := s.savePaired(ctx); err != nil {
		return fmt.Errorf("the link could not be removed from Silo's storage (%w); the plug-in keeps trying", err)
	}
	s.save(ctx)
	return nil
}

// halt cancels the running check's and sample job's work and waits for a
// write to Silo or the website they have under way, which the cancel cuts
// short.
func (s *Syncer) halt(stops ...context.CancelFunc) {
	for _, stop := range stops {
		if stop != nil {
			stop()
		}
	}
	s.writing.Lock()
	s.writing.Unlock() // it only waits for the writes under way
}

// A fence is what a check started under: the link generation, the link,
// and the plug-in's settings. The check writes to Silo or the website only
// while all three hold (guard), and records its status only while the
// generation does (updateFor).
type fence struct {
	gen  uint64
	link string
	cfg  string
}

// settingsID fingerprints the plug-in's settings (in memory only).
func (s *Syncer) settingsID() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%#v", s.rt.settings()))
	return hex.EncodeToString(sum[:8])
}

// holds reports whether work started under f may still write.
func (s *Syncer) holds(ctx context.Context, f fence) bool {
	s.mu.Lock()
	gen := s.gen
	s.mu.Unlock()
	if gen != f.gen {
		return false
	}
	link, _ := s.link(ctx)
	return link == f.link && s.settingsID() == f.cfg
}

// guard runs the writes of a check started under f, refusing each with
// errStale once f no longer holds.
func (s *Syncer) guard(ctx context.Context, f fence) writeGuard {
	return func(write func() error) error {
		s.writing.RLock()
		defer s.writing.RUnlock()
		if !s.holds(ctx, f) {
			return errStale
		}
		return write()
	}
}

// updateFor changes the status for the check started under f, unless the
// link changed since (Unlink or a new pairing reset the status).
func (s *Syncer) updateFor(f fence, fn func(st *SyncStatus)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen != f.gen {
		return false
	}
	fn(&s.st)
	return true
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
	checked := st.LinkID == linkID(link)
	if checked {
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
		// Pairing's profile until the website answers: then its word
		// counts, "no profile" included.
		if out.Profile == "" && !(checked && st.Answered) {
			out.Profile = paired.Profile
		}
		if out.BadgarrURL == "" {
			out.BadgarrURL = paired.URL
		}
	}
	out.BadgarrURL, out.BadgarrName = shownAddress(out.BadgarrURL)
	return out
}

// tailnet is the range Tailscale and other carrier-grade NATs use.
var tailnet = netip.MustParsePrefix("100.64.0.0/10") // NOSONAR: a range to compare with, not an address that is used

// shownAddress is the website's address for the page: a link that opens it
// and its name. The website gives the address set on it, or else the one
// the plug-in reached it at, which can be the host's IP address. That is
// never shown, and only one on the home network is worth a link: a public
// one names the server to whoever sees the page.
func shownAddress(raw string) (link, name string) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", ""
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil {
		return raw, strings.TrimRight(u.Host+u.Path, "/")
	}
	if ip = ip.Unmap(); ip.IsPrivate() || ip.IsLoopback() || tailnet.Contains(ip) {
		return raw, ""
	}
	return "", ""
}

// siteErr is a transport error on the way to BadgARR without its IP
// address: "dial: connect: connection refused".
func siteErr(err error) error {
	err = netErr(err)
	var op *net.OpError
	if errors.As(err, &op) && op.Err != nil {
		return fmt.Errorf("%s: %w", op.Op, op.Err)
	}
	return err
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
	var idle time.Time
	for {
		force := false
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
			force = s.takeKick()
		case <-tick.C:
			link, _ := s.link(ctx)
			if link == "" {
				if time.Since(idle) >= time.Minute {
					idle = time.Now()
					s.idle(ctx)
				}
				continue
			}
			s.mu.Lock()
			next := s.st.NextCheck
			s.mu.Unlock()
			if time.Now().Before(next) {
				continue
			}
		}
		s.SyncOnce(ctx, force)
	}
}

// idle is Run's work while no link is in use: saving a forgotten link
// (Unlink) when that failed before, so it does not come back at a restart.
func (s *Syncer) idle(ctx context.Context) {
	_ = s.savePaired(ctx)
}

// SyncOnce checks the link and applies the profile when it changed (or
// when force is set).
func (s *Syncer) SyncOnce(ctx context.Context, force bool) {
	s.run.Lock()
	defer s.run.Unlock()
	s.load(ctx)
	_ = s.savePaired(ctx)
	s.mu.Lock()
	gen := s.gen // before the link: an Unlink in between fences this check
	s.mu.Unlock()
	link, source := s.link(ctx)
	if link == "" {
		s.update(func(st *SyncStatus) { st.Locked, st.Message, st.OK = false, "", false })
		return
	}
	// The check's own context, which Unlink and a new pairing cancel.
	rctx, stop := context.WithCancel(ctx)
	defer stop()
	f := fence{gen: gen, link: link, cfg: s.settingsID()}
	s.mu.Lock()
	s.stopRun = stop
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.stopRun = nil
		s.mu.Unlock()
	}()

	every := defaultSyncEvery
	if !s.updateFor(f, func(st *SyncStatus) {
		if st.LinkID != linkID(link) { // a new link: start over
			*st = SyncStatus{LinkID: linkID(link), Job: st.Job}
		}
		st.Running = true
		if st.Every > 0 {
			every = time.Duration(st.Every) * time.Second
		}
	}) {
		return
	}
	// finishIn ends the check; the next one comes after wait.
	finishIn := func(ok bool, msg string, wait time.Duration) {
		if s.updateFor(f, func(st *SyncStatus) {
			st.OK, st.Message, st.Running, st.LastCheck = ok, msg, false, time.Now()
			st.NextCheck = time.Now().Add(wait)
		}) {
			s.save(ctx)
		}
	}
	finish := func(ok bool, msg string) { finishIn(ok, msg, every) }
	if err := checkLink(link); err != nil {
		finish(false, err.Error())
		return
	}
	// After a good check, BadgARR gets fresh poster samples now and then,
	// and the plug-in's new log lines.
	defer s.maybeSamples(f, force)
	defer s.maybeSendLogs(f)

	// waitRetry ends a check that found the profile unchanged while a
	// failed apply waits for its retry: the failure stays shown.
	waitRetry := func() {
		if s.updateFor(f, func(st *SyncStatus) {
			st.OK, st.Running, st.LastCheck = false, false, time.Now()
			st.NextCheck = time.Now().Add(every)
		}) {
			s.save(ctx)
		}
	}
	// unchanged ends a check whose answer changes nothing, and sends a
	// report the website has not taken yet.
	unchanged := func(waiting bool) {
		if waiting {
			waitRetry()
		} else {
			finish(true, "Up to date.")
		}
		s.resendReport(rctx, f)
	}

	cctx, cancel := context.WithTimeout(rctx, 2*time.Minute)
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
		s.updateFor(f, func(st *SyncStatus) { st.Revision = "" }) // still due if this check fails
	case failed != "" && time.Now().Before(retryAt):
		sent, waiting = failed, true
	case failed != "":
		sent = ""
	}
	p, err := s.fetch(cctx, link, source, sent)
	if errors.Is(err, errNotModified) {
		s.updateFor(f, func(st *SyncStatus) { st.Answered = true })
		unchanged(waiting)
		return
	}
	if err != nil {
		finish(false, err.Error())
		return
	}
	if p.CheckSeconds > 0 {
		every = max(time.Duration(p.CheckSeconds)*time.Second, minSyncEvery)
	}
	s.updateFor(f, func(st *SyncStatus) {
		st.Server, st.Locked, st.BadgarrURL, st.Every = p.Server, p.Locked, p.URL, int(every/time.Second)
		st.Profile, st.Answered = "", true
		if p.Profile != nil {
			st.Profile = p.Profile.Name
		}
	})
	if p.Revision != "" && p.Revision == sent {
		unchanged(waiting)
		return
	}
	if p.Apply == nil {
		s.updateFor(f, func(st *SyncStatus) {
			st.Revision = p.Revision
			st.Failed, st.Retries, st.RetryAt = "", 0, time.Time{}
		})
		msg := "BadgARR has no profile chosen for this server, so the badges are left as they are."
		finish(true, msg)
		s.report(rctx, f, true, msg, p.Revision, 0)
		return
	}

	if p.Paused {
		s.updateFor(f, func(st *SyncStatus) {
			st.Revision = p.Revision
			st.Failed, st.Retries, st.RetryAt = "", 0, time.Time{}
		})
		msg := "Syncing is paused for this server on BadgARR, so Silo keeps its badges as they are."
		finish(true, msg)
		s.report(rctx, f, true, msg, p.Revision, 0)
		return
	}

	out := s.apply(rctx, p, f)
	if !s.holds(ctx, f) {
		// The link or the settings changed while it ran: what it did is
		// not this link's result. The next check starts from there.
		s.updateFor(f, func(st *SyncStatus) { st.Running = false })
		return
	}
	s.updateFor(f, func(st *SyncStatus) {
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
	// An apply that asked to be tried again soon (another badge job was
	// running) gets its next check then, not after the usual interval.
	wait := every
	if out.retryIn > 0 && out.retryIn < wait {
		wait = out.retryIn
	}
	finishIn(out.ok, out.msg, wait)
	s.report(rctx, f, out.ok, out.msg, p.Revision, out.applied, out.held)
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
		return nil, fmt.Errorf("cannot reach BadgARR: %v", siteErr(err)) // without the link, a secret
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified:
		return nil, errNotModified
	case resp.StatusCode == http.StatusNotFound && source == sourceSettings:
		return nil, errors.New("BadgARR does not know the BadgARR key in the plug-in's settings (it was replaced or the server was removed). Copy the server's key again from BadgARR › Settings › Connections")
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
	// backoff: badge images were uploaded or could not be, so the retry
	// waits (retryDelay) instead of uploading the whole profile at every check.
	backoff bool
	// retryIn, when set, brings the next check forward to that long from
	// now (it never pushes it later than the usual interval).
	retryIn time.Duration
	// held: the removal guard held the sync back (Apply.Guard).
	held bool
}

// retryNote ends the message of an apply that will be retried.
const retryNote = "The plug-in tries again by itself; press Sync now to try at once."

// apply runs the profile: badge images, size and places in one write, then
// the rating badges, then (on a locked server) the images no badge uses any
// more, so Silo's 256-image library does not fill up. It is ok only when
// every part went through: a badge image that could not be uploaded leaves
// the profile to be applied again. Every write goes through the guard of
// the check that started it (f).
func (s *Syncer) apply(ctx context.Context, p *badgekit.SyncPayload, f fence) applyOutcome {
	guard := s.guard(ctx, f)
	client := s.rt.siloClient(ctx)
	if !client.HasCredentials() {
		return applyOutcome{msg: "The plug-in is not connected to Silo, so it cannot change Silo's badges. Press Connect to Silo on the plug-in page."}
	}
	if s.jobs.running() {
		return applyOutcome{msg: "Another badge job is running; the plug-in tries again in a minute.", retryIn: time.Minute}
	}
	req := ApplyRequest{Apply: *p.Apply}
	if strings.TrimSpace(req.PackName) == "" {
		req.PackName = "BadgARR"
	}
	if len(req.Assignments) == 0 && req.BadgeSize == 0 && req.Ratings == nil && len(req.Positions) == 0 && len(req.BadgeOn) == 0 {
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
	s.updateFor(f, func(st *SyncStatus) { st.Job = job.ID })
	var res applyResult
	// skippedText lists the badge images that could not be uploaded.
	skippedText := func() string {
		return fmt.Sprintf("%s could not be uploaded, so the badge values they were for keep the image they had:\n%s",
			plural(len(res.skipped), "badge image"), strings.Join(res.skipped, "\n"))
	}
	// A locked server's badges come only from BadgARR, so images no badge
	// shows any more are removed, also after a failure: Silo's library holds
	// at most 256, and a full one takes no new image.
	clearUnused := func() (cleared string) {
		if !p.Locked {
			return ""
		}
		refs, err := UnusedImages(actx, client)
		if err != nil || len(refs) == 0 {
			return ""
		}
		if err := guard(func() (err error) { cleared, err = DeleteImages(actx, client, refs); return err }); err != nil {
			s.logger.Warn("clearing unused badge images failed", "error", err)
			return ""
		}
		return cleared
	}
	fail := func(prefix string, err error) applyOutcome {
		job.end("failed", "", err)
		clearUnused()
		msg := prefix + err.Error()
		if len(res.skipped) > 0 {
			msg += "\n" + skippedText() + "\n" + retryNote
		}
		return applyOutcome{msg: msg, applied: res.applied, backoff: len(res.skipped) > 0 || len(res.scales) > 0}
	}

	var parts []string
	res, err := runApply(actx, client, req, job, guard)
	s.keepScales(ctx, res)
	var held *heldError
	if errors.As(err, &held) {
		job.end("held", "", err)
		clearUnused()
		s.logger.Warn("badgarr profile held back by the removal guard", "profile", req.PackName, "removed", held.removed, "of", held.total)
		return applyOutcome{held: true, backoff: true, msg: "Held back by the removal guard: " + held.Error() +
			". If that is what you want, press Apply anyway for this server on BadgARR (Connections). Until then Silo keeps its badges as they are."}
	}
	if err != nil {
		return fail("Applying the profile failed: ", err)
	}
	if res.summary != "" {
		parts = append(parts, res.summary)
	}
	if req.Ratings != nil {
		job.logf("Saving the rating badges…")
		var msg string
		err := guard(func() error {
			var err error
			msg, err = SaveRatings(actx, client, req.Ratings)
			return err
		})
		if err != nil {
			prefix := "Saving the rating badges failed: "
			if res.summary != "" {
				prefix = "The badge images were applied, but saving the rating badges failed: "
			}
			return fail(prefix, err)
		}
		parts = append(parts, msg)
	}
	if cleared := clearUnused(); cleared != "" {
		parts = append(parts, "Cleared old images: "+cleared)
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

// keepScales remembers the artwork scale of the images an apply uploaded,
// and saves the scales of the images Silo shows (and those just uploaded).
func (s *Syncer) keepScales(ctx context.Context, res applyResult) {
	if len(res.scales) == 0 && res.shown == nil {
		return
	}
	recordScales(res.scales)
	var keep map[string]bool
	if res.shown != nil {
		keep = map[string]bool{}
		for ref := range res.shown {
			keep[ref] = true
		}
		for ref := range res.scales {
			keep[ref] = true
		}
	}
	if err := writeJSON(context.WithoutCancel(ctx), s.store, scalesKey, keptScales(keep)); err != nil {
		s.logger.Warn("badge image scales not saved", "error", err)
	}
}

// maxReportMsg is how much of a report's message the website keeps. It
// refuses a report over 16 KB, as many failed images would make it.
const maxReportMsg = 2000

// report tells BadgARR how the sync went. It stays pending until the
// website takes it, and later checks send it again (resendReport).
func (s *Syncer) report(ctx context.Context, f fence, ok bool, msg, revision string, applied int, held ...bool) {
	if r := []rune(msg); len(r) > maxReportMsg {
		msg = string(r[:maxReportMsg])
	}
	rep := badgekit.SyncReport{OK: ok, Message: msg, Revision: revision, Applied: applied, Plugin: s.rt.manifest.GetVersion(), At: time.Now().UTC()}
	rep.Held = len(held) > 0 && held[0]
	if !s.updateFor(f, func(st *SyncStatus) { st.PendingReport = &rep }) {
		return
	}
	s.save(context.WithoutCancel(ctx))
	s.sendReport(ctx, f, rep)
}

// resendReport sends the report the website has not taken yet, if any.
func (s *Syncer) resendReport(ctx context.Context, f fence) {
	var rep *badgekit.SyncReport
	s.updateFor(f, func(st *SyncStatus) { rep = st.PendingReport })
	if rep != nil {
		s.sendReport(ctx, f, *rep)
	}
}

// errReportRefused is a report the website will never take (a 4xx).
var errReportRefused = errors.New("BadgARR refused the report")

func (s *Syncer) sendReport(ctx context.Context, f fence, rep badgekit.SyncReport) {
	err := s.guard(ctx, f)(func() error { return s.postReport(ctx, f.link, rep) })
	switch {
	case errors.Is(err, errStale):
		return
	case errors.Is(err, errReportRefused):
		s.logger.Warn("badgarr report dropped", "error", err)
	case err != nil:
		s.logger.Warn("badgarr report failed; it is sent again at the next check", "error", err)
		return
	}
	if s.updateFor(f, func(st *SyncStatus) {
		if st.PendingReport != nil && st.PendingReport.At.Equal(rep.At) && st.PendingReport.Revision == rep.Revision {
			st.PendingReport = nil
		}
	}) {
		s.save(context.WithoutCancel(ctx))
	}
}

// postReport posts one report: nil once the website took it.
func (s *Syncer) postReport(ctx context.Context, link string, rep badgekit.SyncReport) error {
	body, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, strings.TrimRight(link, "/")+"/report", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach BadgARR: %v", siteErr(err)) // without the link, a secret
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("BadgARR answered %d", resp.StatusCode)
	default:
		return fmt.Errorf("%w: it answered %d", errReportRefused, resp.StatusCode)
	}
}
