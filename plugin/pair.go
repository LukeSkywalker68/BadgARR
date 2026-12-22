package main

import (
	"bytes"
	"context"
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

// Pairing with the website (docs/connect.md §2): the plug-in asks the
// website for a code, a person approves it there, and the plug-in collects
// its sync link. Like Silo's device sign-in, but the other way round.

// PairState is a pairing that is waiting or just failed (Status.badgarr.pair).
type PairState struct {
	BadgarrURL string    `json:"badgarrUrl"`
	UserCode   string    `json:"userCode"`
	VerifyURL  string    `json:"verifyUrl"`
	ExpiresAt  time.Time `json:"expiresAt"`
	State      string    `json:"state"`
	Message    string    `json:"message"`
}

type pairRun struct {
	state      PairState
	deviceCode string
	cancel     context.CancelFunc
	finished   time.Time
}

// pairer runs one pairing at a time.
type pairer struct {
	rt      *runtimeServer
	logger  hclog.Logger
	http    *http.Client
	pollMin time.Duration // shortest wait between polls (tests shorten it)
	// approved keeps the collected link; an error fails the pairing.
	approved func(ctx context.Context, link pairedLink) error

	mu  sync.Mutex
	run *pairRun
	// gen counts starts and cancels: a start whose count is no longer
	// current was canceled or replaced while the website answered.
	gen int
	// commitMu orders keeping an approved link with Cancel: a canceled
	// pairing never stores its link afterwards.
	commitMu sync.Mutex
}

// pairCollectFor mirrors the website's pairCollectFor (pair.go): an
// approval made just before the code expired can still be collected this
// long after, so the plug-in keeps polling until then.
const pairCollectFor = 10 * time.Minute

// errPairCanceled answers a Start that a Cancel (or a newer Start) overtook.
var errPairCanceled = errors.New("pairing was canceled")

func newPairer(rt *runtimeServer, logger hclog.Logger, approved func(context.Context, pairedLink) error) *pairer {
	return &pairer{rt: rt, logger: logger, http: &http.Client{Timeout: 30 * time.Second}, pollMin: defaultPoll, approved: approved}
}

// normalizeWebsiteURL turns what the administrator typed into the website's
// base address: http or https, no query, fragment or trailing slash. A bare
// host gets https://.
func normalizeWebsiteURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("enter the address of your BadgARR website, such as https://badgarr.example.com")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("that is not a web address; use your BadgARR website's address, such as https://badgarr.example.com")
	}
	u.RawQuery, u.ForceQuery = "", false
	u.Fragment, u.RawFragment = "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// verifyURLFor is the approval page the administrator's browser opens. The
// plug-in page opens it from Silo's admin, so the website's own verifyUrl is
// used only when it is an http(s) address on the website's own scheme, host
// and port; anything else (a javascript: URL, another site) gets the usual
// pairing page on base.
func verifyURLFor(base, raw, userCode string) string {
	fallback := base + "/#/pair?code=" + digitsOf(userCode)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	b, err := url.Parse(base)
	if err != nil {
		return fallback
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Opaque != "" ||
		u.Scheme != b.Scheme || !strings.EqualFold(u.Hostname(), b.Hostname()) || portOf(u) != portOf(b) {
		return fallback
	}
	return u.String()
}

// State returns the pairing that is waiting or just failed, or nil.
func (p *pairer) State() *PairState {
	p.mu.Lock()
	defer p.mu.Unlock()
	run := p.run
	if run == nil || (!run.finished.IsZero() && time.Since(run.finished) > failedShown) {
		return nil
	}
	st := run.state
	return &st
}

func (p *pairer) post(ctx context.Context, endpoint string, body any) (*http.Response, []byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp, out, err
}

// websiteError reads the {"error"} a website answer carries.
func websiteError(data []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && strings.TrimSpace(e.Error) != "" {
		return strings.TrimSpace(e.Error)
	}
	return ""
}

// Start asks the website at rawURL for a pairing code and polls it in the
// background. A pairing that was waiting is stopped.
func (p *pairer) Start(ctx context.Context, rawURL string) (PairState, error) {
	base, err := normalizeWebsiteURL(rawURL)
	if err != nil {
		return PairState{}, err
	}
	p.mu.Lock()
	p.gen++
	gen := p.gen
	p.mu.Unlock()
	body := badgekit.PairStartRequest{Name: "Silo", Plugin: p.rt.manifest.GetVersion()}
	if info := p.rt.hostInfo(ctx); info != nil {
		if strings.TrimSpace(info.HostName) != "" && (info.HostRole == "" || info.HostRole == "api") {
			body.Name = strings.TrimSpace(info.HostName)
		}
		body.Silo = strings.TrimRight(strings.TrimSpace(info.PublicBaseURL), "/")
	}
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, data, err := p.post(sctx, base+"/pair/start", body)
	if err != nil {
		return PairState{}, fmt.Errorf("cannot reach BadgARR at %s: %v", base, siteErr(err))
	}
	switch {
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated:
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return PairState{}, fmt.Errorf("no BadgARR website answered at %s; check the address (it is the address you open BadgARR at)", base)
	case resp.StatusCode == http.StatusTooManyRequests:
		return PairState{}, errors.New("BadgARR asked the plug-in to slow down; try again in a minute")
	default:
		msg := websiteError(data)
		if msg == "" {
			msg = fmt.Sprintf("it answered %d", resp.StatusCode)
		}
		return PairState{}, fmt.Errorf("BadgARR at %s did not start pairing: %s", base, msg)
	}
	var start badgekit.PairStart
	if err := json.Unmarshal(data, &start); err != nil || start.DeviceCode == "" || start.UserCode == "" {
		// The message starts with words, not the address: the page capitalizes
		// its first letter, which would turn "http://" into "Http://".
		return PairState{}, fmt.Errorf("the website at %s did not answer like BadgARR; check the address", base)
	}
	verify := verifyURLFor(base, start.VerifyURL, start.UserCode)
	expires := start.ExpiresAt
	if expires.IsZero() {
		expires = time.Now().Add(15 * time.Minute)
	}
	// The run outlives the request that starts it (the page polls it), so it
	// keeps the request's values but not its cancellation.
	runCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	run := &pairRun{
		state:      PairState{BadgarrURL: base, UserCode: start.UserCode, VerifyURL: verify, ExpiresAt: expires, State: statePending},
		deviceCode: start.DeviceCode,
		cancel:     stop,
	}
	p.mu.Lock()
	if p.gen != gen {
		// Canceled (or started again) while the website answered: the
		// cancel wins. The unused code expires on the website by itself.
		p.mu.Unlock()
		stop()
		return PairState{}, errPairCanceled
	}
	old := p.run
	p.run = run
	p.mu.Unlock()
	if old != nil {
		old.cancel()
	}
	st := run.state
	go p.poll(runCtx, run, st.BadgarrURL, st.ExpiresAt, time.Duration(start.Interval)*time.Second)
	return st, nil
}

// Cancel stops a pairing that is waiting, or still starting. A link the
// pairing collected is kept only if it was stored before the cancel.
func (p *pairer) Cancel() {
	p.commitMu.Lock()
	defer p.commitMu.Unlock()
	p.mu.Lock()
	p.gen++
	run := p.run
	p.run = nil
	p.mu.Unlock()
	if run != nil {
		run.cancel()
	}
}

func (p *pairer) finish(run *pairRun, state, msg string) {
	run.cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run != run {
		return
	}
	if state == "" {
		p.run = nil
		return
	}
	run.state.State, run.state.Message, run.finished = state, msg, time.Now()
}

// commit keeps run's link, unless run was canceled or replaced first.
func (p *pairer) commit(run *pairRun, link pairedLink) bool {
	p.commitMu.Lock()
	defer p.commitMu.Unlock()
	p.mu.Lock()
	current := p.run == run
	p.mu.Unlock()
	if !current {
		return false
	}
	wctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := p.approved(wctx, link); err != nil {
		p.logger.Warn("paired link kept in memory only", "error", err)
	}
	return true
}

func (p *pairer) wait(interval time.Duration) time.Duration {
	if interval < p.pollMin {
		return p.pollMin
	}
	return interval
}

func (p *pairer) poll(ctx context.Context, run *pairRun, base string, deadline time.Time, interval time.Duration) {
	wait := p.wait(interval)
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		// The website answers "expired" for a code nobody approved in time;
		// an approval just before expiry stays collectable a while longer.
		if time.Now().After(deadline.Add(pairCollectFor)) {
			p.finish(run, stateExpired, "The code expired before anyone approved it. Pair again to get a new one.")
			return
		}
		pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		resp, data, err := p.post(pctx, base+"/pair/poll", badgekit.PairPollRequest{DeviceCode: run.deviceCode})
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			continue // the website is unreachable for a moment; keep trying until the code expires
		}
		switch resp.StatusCode {
		case http.StatusOK:
		case http.StatusTooManyRequests:
			wait = p.wait(min(max(2*wait, retryAfter(resp.Header.Get("Retry-After"), 1)), maxPollWait))
			continue
		case http.StatusNotFound:
			p.finish(run, stateFailed, "The BadgARR website no longer knows this pairing request. Pair again.")
			return
		default:
			continue
		}
		var answer badgekit.PairPoll
		if err := json.Unmarshal(data, &answer); err != nil {
			continue
		}
		switch answer.Status {
		case badgekit.PairPending:
		case badgekit.PairApproved:
			if checkLink(answer.Link) != nil {
				p.finish(run, stateFailed, "BadgARR approved the pairing but sent no usable sync link. Pair again.")
				return
			}
			link := pairedLink{Link: answer.Link, URL: base, Server: answer.Server, Profile: answer.Profile, Paired: time.Now()}
			if !p.commit(run, link) {
				p.logger.Info("pairing approved after it was canceled; link not kept", "website", base)
				return
			}
			p.logger.Info("paired with BadgARR", "website", base, "server", answer.Server)
			p.finish(run, "", "")
			return
		case badgekit.PairDenied:
			p.finish(run, stateDenied, "The pairing was denied on the BadgARR website. Pair again to try once more.")
			return
		case badgekit.PairExpired:
			p.finish(run, stateExpired, "The code expired before anyone approved it. Pair again to get a new one.")
			return
		case badgekit.PairConsumed:
			p.finish(run, stateFailed, "The BadgARR website already handed out this pairing's link. Pair again.")
			return
		}
	}
}
