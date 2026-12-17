package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// flakyStore is a memory store whose writes can be made to fail.
type flakyStore struct {
	mu   sync.Mutex
	m    map[string][]byte
	fail map[string]bool // key -> writes fail; "*" fails every key
}

func newFlakyStore() *flakyStore {
	return &flakyStore{m: map[string][]byte{}, fail: map[string]bool{}}
}

func (s *flakyStore) Read(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok, nil
}

func (s *flakyStore) Write(_ context.Context, key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail[key] || s.fail["*"] {
		return errors.New("storage refused the write")
	}
	s.m[key] = append([]byte(nil), value...)
	return nil
}

func (s *flakyStore) setFail(key string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[key] = on
}

func (s *flakyStore) get(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.m[key])
}

// gate is a handler step that waits until it is opened, and says when a
// request arrived.
type gate struct {
	arrived chan struct{}
	open    chan struct{}
	once    sync.Once
}

func newGate() *gate { return &gate{arrived: make(chan struct{}, 8), open: make(chan struct{})} }

func (g *gate) wait() {
	g.arrived <- struct{}{}
	<-g.open
}

func (g *gate) release() { g.once.Do(func() { close(g.open) }) }

func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func testAuth(store stateStore) *siloAuth {
	a := newSiloAuth(store, hclog.NewNullLogger())
	a.pollMin = 5 * time.Millisecond
	return a
}

// Item 1: a refresh that finishes after Disconnect does not bring the
// session back; a profile found for an old session is not stored on a new
// one.
func TestRefreshAfterDisconnectIsDropped(t *testing.T) {
	g, g2 := newGate(), newGate()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/refresh":
			g.wait()
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a2", "refresh_token": "r2", "expires_in": 3600})
		case "/api/v2/profiles":
			g2.wait()
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "7", "is_primary": true}})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()
	store := newFlakyStore()
	a := testAuth(store)
	ctx := context.Background()
	c := &SiloClient{BaseURL: srv.URL, Creds: a}
	a.update(ctx, func(*SiloSession) *SiloSession {
		return &SiloSession{AccessToken: "a1", RefreshToken: "r1", Expires: time.Now().Add(time.Hour), Server: srv.URL}
	})

	done := make(chan error, 1)
	go func() { done <- a.refreshNow(ctx, c, "a1") }()
	waitFor(t, g.arrived, "the refresh")
	if err := a.Disconnect(ctx, c); err != nil {
		t.Fatal(err)
	}
	g.release()
	if err := <-done; !errors.Is(err, errSessionEnded) {
		t.Fatalf("refresh after disconnect: %v", err)
	}
	if a.Connected(ctx) || store.get(siloSessionKey) != "{}" {
		t.Fatalf("disconnect undone: stored %q", store.get(siloSessionKey))
	}

	// A profile looked up for one session is not stored on the next one.
	a.update(ctx, func(*SiloSession) *SiloSession {
		return &SiloSession{AccessToken: "b1", RefreshToken: "rb1", Server: srv.URL}
	})
	got := make(chan string, 1)
	go func() { id, _ := a.Forbidden(ctx, c, ""); got <- id }()
	waitFor(t, g2.arrived, "the profile lookup")
	a.update(ctx, func(*SiloSession) *SiloSession {
		return &SiloSession{AccessToken: "c1", RefreshToken: "rc1", Server: srv.URL}
	})
	g2.release()
	if id := <-got; id != "7" {
		t.Fatalf("retry profile %q", id)
	}
	if s := a.session(ctx); s.AccessToken != "c1" || s.ProfileID != "" {
		t.Fatalf("the new session took the old one's profile: %+v", s)
	}
}

// Item 2: a token pair that could not be saved is saved at the next use.
func TestSessionSaveRetried(t *testing.T) {
	store := newFlakyStore()
	a := testAuth(store)
	ctx := context.Background()
	store.setFail(siloSessionKey, true)
	a.update(ctx, func(*SiloSession) *SiloSession { return &SiloSession{AccessToken: "a1", RefreshToken: "r1"} })
	if store.get(siloSessionKey) != "" || !a.dirty {
		t.Fatalf("stored %q, dirty %v", store.get(siloSessionKey), a.dirty)
	}
	store.setFail(siloSessionKey, false)
	if s := a.session(ctx); s == nil || s.AccessToken != "a1" {
		t.Fatalf("session %+v", s)
	}
	if !strings.Contains(store.get(siloSessionKey), `"a1"`) || a.dirty {
		t.Fatalf("not saved on the next use: %q", store.get(siloSessionKey))
	}
}

// Item 3: Disconnect fails only when neither Silo nor the storage forgot
// the session.
func TestDisconnectReportsUnsavedRemoval(t *testing.T) {
	ctx := context.Background()
	gone := httptest.NewServer(http.NotFoundHandler())
	goneURL := gone.URL
	gone.Close() // Silo unreachable

	store := newFlakyStore()
	a := testAuth(store)
	a.update(ctx, func(*SiloSession) *SiloSession { return &SiloSession{AccessToken: "a1", Server: goneURL} })
	store.setFail(siloSessionKey, true)
	if err := a.Disconnect(ctx, &SiloClient{BaseURL: goneURL}); !errors.Is(err, errDisconnectNotSaved) {
		t.Fatalf("disconnect with Silo and storage down: %v", err)
	}
	if a.Connected(ctx) {
		t.Fatal("still connected in memory")
	}
	store.setFail(siloSessionKey, false)
	a.session(ctx) // the next use removes it
	if store.get(siloSessionKey) != "{}" {
		t.Fatalf("removal not retried: %q", store.get(siloSessionKey))
	}

	// Silo ended the session: a storage failure alone is no error.
	silo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer silo.Close()
	a.update(ctx, func(*SiloSession) *SiloSession { return &SiloSession{AccessToken: "a2", Server: silo.URL} })
	store.setFail(siloSessionKey, true)
	if err := a.Disconnect(ctx, &SiloClient{BaseURL: silo.URL}); err != nil {
		t.Fatalf("disconnect after Silo's logout: %v", err)
	}
}

// Item 4: a Cancel while Silo answers the start wins, and an approval of a
// canceled sign-in is ignored.
func TestSignInCancelDuringStart(t *testing.T) {
	g := newGate()
	var mu sync.Mutex
	var canceled []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v2/auth/device/start":
			g.wait()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"device_code": "dc-1", "user_code": "1234-5678", "expires_in": 900})
		case "/api/v2/auth/device/cancel":
			mu.Lock()
			canceled = append(canceled, body["device_code"])
			mu.Unlock()
		}
	}))
	defer srv.Close()
	a := testAuth(newFlakyStore())
	ctx := context.Background()
	c := &SiloClient{BaseURL: srv.URL}

	done := make(chan error, 1)
	go func() { _, err := a.Connect(ctx, c); done <- err }()
	waitFor(t, g.arrived, "the start")
	a.Cancel(ctx)
	g.release()
	if err := <-done; !errors.Is(err, errConnectCanceled) {
		t.Fatalf("connect: %v", err)
	}
	mu.Lock()
	withdrawn := strings.Join(canceled, ",")
	mu.Unlock()
	if a.ConnectState() != nil || withdrawn != "dc-1" {
		t.Fatalf("state %v, withdrawn %q", a.ConnectState(), withdrawn)
	}

	// An approval that arrives after Cancel is not stored.
	run := &connectRun{client: c, cancel: func() {}}
	a.signedIn(run, &SiloSession{AccessToken: "late"})
	if a.Connected(ctx) {
		t.Fatal("a canceled sign-in was stored")
	}
}

// Item 4, pairing: the same for Pair with BadgARR.
func TestPairingCancelDuringStart(t *testing.T) {
	g := newGate()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.wait()
		_ = json.NewEncoder(w).Encode(badgekit.PairStart{DeviceCode: "bgd_1", UserCode: "1234-5678", ExpiresAt: time.Now().Add(time.Minute)})
	}))
	defer site.Close()
	rt, _ := newTestRuntime(t, "")
	done := make(chan error, 1)
	go func() { _, err := rt.pair.Start(context.Background(), site.URL); done <- err }()
	waitFor(t, g.arrived, "the start")
	rt.pair.Cancel()
	g.release()
	if err := <-done; !errors.Is(err, errPairCanceled) {
		t.Fatalf("start: %v", err)
	}
	if rt.pair.State() != nil {
		t.Fatalf("pairing installed after cancel: %+v", rt.pair.State())
	}
	// A link collected for a canceled pairing is not kept.
	stored := false
	rt.pair.approved = func(context.Context, pairedLink) error { stored = true; return nil }
	if rt.pair.commit(&pairRun{cancel: func() {}}, pairedLink{Link: "http://x/sync/" + badgekit.SyncTokenPrefix + "a"}) || stored {
		t.Fatal("a canceled pairing kept its link")
	}
}

// Item 5: Silo answering 429 with a long Retry-After does not keep the
// sign-in pending past the code's expiry.
func TestSignInBackoffStopsAtExpiry(t *testing.T) {
	var polls int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/device/start":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"device_code": "dc-1", "user_code": "1234-5678",
				"expires_at": time.Now().Add(300 * time.Millisecond).UTC().Format(time.RFC3339Nano)})
		case "/api/v2/auth/device/poll":
			mu.Lock()
			polls++
			mu.Unlock()
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	a := testAuth(newFlakyStore())
	if _, err := a.Connect(context.Background(), &SiloClient{BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the poll to end the expired code", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.connect != nil && !a.connect.finished.IsZero() && a.connect.state.State == stateExpired
	})
	mu.Lock()
	n := polls
	mu.Unlock()
	if n < 2 { // one 429, then the last poll at expiry
		t.Fatalf("%d polls", n)
	}

	// Past its expiry a code is no longer reported as pending, even before
	// the poll ends it.
	a.mu.Lock()
	a.connect = &connectRun{state: ConnectState{State: statePending, ExpiresAt: time.Now().Add(-time.Second)}, cancel: func() {}}
	a.mu.Unlock()
	if st := a.ConnectState(); st.State != stateExpired || st.Message != codeExpired {
		t.Fatalf("expired code: %+v", st)
	}
}

// Item 6: an approval collected after the code's own expiry (within the
// website's collection window) still pairs.
func TestPairingCollectsLateApproval(t *testing.T) {
	expires := time.Now().Add(100 * time.Millisecond)
	link := "http://badgarr.test/sync/" + badgekit.SyncTokenPrefix + "late"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pair/start":
			_ = json.NewEncoder(w).Encode(badgekit.PairStart{DeviceCode: "bgd_1", UserCode: "1234-5678", ExpiresAt: expires})
		case "/pair/poll":
			if time.Now().Before(expires.Add(200 * time.Millisecond)) {
				w.WriteHeader(http.StatusServiceUnavailable) // a hiccup across the expiry
				return
			}
			_ = json.NewEncoder(w).Encode(badgekit.PairPoll{Status: badgekit.PairApproved, Link: link, Server: "Living room"})
		}
	}))
	defer site.Close()
	rt, _ := newTestRuntime(t, "")
	if _, err := rt.pair.Start(context.Background(), site.URL); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the late collection", func() bool { l, _ := rt.syncer.link(context.Background()); return l == link })
	if st := rt.pair.State(); st != nil {
		t.Fatalf("pairing state after collection: %+v", st)
	}
}

func configureSetup(t *testing.T, rt *runtimeServer, fields map[string]any) {
	t.Helper()
	setup, _ := structpb.NewStruct(fields)
	if _, err := rt.Configure(context.Background(), &pluginv1.ConfigureRequest{Config: []*pluginv1.ConfigEntry{{Key: "setup", Value: setup}}}); err != nil {
		t.Fatal(err)
	}
}

// Items 7 and 8: another Silo address or key forces the next sync and
// empties the preview's poster pool; the settings sent at start-up and
// other changes do not force it.
func TestSettingsChangeForcesSync(t *testing.T) {
	rt, _ := newTestRuntime(t, "")
	base := map[string]any{"badgarr_key": "", "silo_api_key": "k1", "server_url": "http://127.0.0.1:8090"}
	configureSetup(t, rt, base)
	if rt.syncer.takeKick() {
		t.Fatal("start-up settings forced a sync")
	}
	rt.posters.mu.Lock()
	rt.posters.cards, rt.posters.at, rt.posters.images = []catalogCard{{Title: "Old Silo's film"}}, time.Now(), map[int][]byte{0: []byte("x")}
	rt.posters.mu.Unlock()

	base["server_url"] = "http://127.0.0.1:8091"
	configureSetup(t, rt, base)
	if !rt.syncer.takeKick() {
		t.Fatal("a new Silo address did not force a sync")
	}
	rt.posters.mu.Lock()
	left := len(rt.posters.cards) + len(rt.posters.images)
	rt.posters.mu.Unlock()
	if left != 0 {
		t.Fatal("the poster pool kept the old Silo's titles")
	}
	base["silo_api_key"] = "k2"
	configureSetup(t, rt, base)
	if !rt.syncer.takeKick() {
		t.Fatal("a new Silo API key did not force a sync")
	}
	base["allow_private_images"] = true
	configureSetup(t, rt, base)
	if rt.syncer.takeKick() {
		t.Fatal("an unrelated setting forced a sync")
	}
	setAllowPrivateImages(false)
	// A new sign-in may be to another Silo too.
	rt.auth.onConnected()
	if !rt.syncer.takeKick() {
		t.Fatal("a new sign-in did not force a sync")
	}
}

// Item 9: a paired link that Silo's storage refused shows a warning until
// it is saved.
func TestPairedLinkNotSavedWarning(t *testing.T) {
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	m.Version = "0.9.0"
	store := newFlakyStore()
	rt := newRuntime(m, store, hclog.NewNullLogger())
	rt.hostInfoFn = func(context.Context) (*runtimehost.HostInfo, error) { return nil, errors.New("no host") }
	ctx := context.Background()
	store.setFail(pairedLinkKey, true)
	link := pairedLink{Link: "https://badgarr.test/sync/" + badgekit.SyncTokenPrefix + "a", URL: "https://badgarr.test"}
	if err := rt.syncer.SetPaired(ctx, link); err == nil {
		t.Fatal("the refused write was not reported")
	}
	_, bg := status(t, rt)
	if bg["linked"] != true || bg["warning"] != pairedNotSavedWarning {
		t.Fatalf("unsaved link: %v", bg)
	}
	store.setFail(pairedLinkKey, false)
	if err := rt.syncer.savePaired(ctx); err != nil {
		t.Fatal(err)
	}
	if _, bg = status(t, rt); bg["warning"] != "" {
		t.Fatalf("warning after saving: %v", bg["warning"])
	}
}

// Item 10: the rating message describes the saved document, including
// badges the profile left as they were.
func TestRatingsMessageFromDocument(t *testing.T) {
	stored := `{"version":2,"items":{"rating_imdb":{"enabled":true,"position":"left-edge"},"rating_tmdb":{"enabled":true}}}`
	var saved string
	silo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/admin/settings":
			_ = json.NewEncoder(w).Encode(map[string]string{cardOverlaysKey: stored})
		case r.Method == http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			saved = string(body)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer silo.Close()
	client := &SiloClient{BaseURL: silo.URL, Creds: APIKey("k")}
	msg, err := SaveRatings(context.Background(), client, []badgekit.RatingSetting{{ID: "rating_tmdb", Enabled: false}})
	if err != nil {
		t.Fatal(err)
	}
	if msg != "Rating badges: showing IMDb." || saved == "" {
		t.Fatalf("message %q (saved %q)", msg, saved)
	}
	if got := ratingsSummary(map[string]any{"rating_rt": map[string]any{"enabled": false}}); got != "Rating badges: turned off." {
		t.Fatalf("all off: %q", got)
	}
}
