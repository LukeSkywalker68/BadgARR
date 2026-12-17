package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"
)

// recorder is a server that answers 401 and remembers every request.
type recorder struct {
	mu   sync.Mutex
	seen []string // "METHOD path bearer body"
}

func (r *recorder) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body strings.Builder
		buf := make([]byte, 4096)
		n, _ := req.Body.Read(buf)
		body.Write(buf[:n])
		r.mu.Lock()
		r.seen = append(r.seen, req.Method+" "+req.URL.Path+" "+req.Header.Get("Authorization")+" "+body.String())
		r.mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (r *recorder) requests() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

func setServerURL(t *testing.T, rt *runtimeServer, server string) {
	t.Helper()
	setup, _ := structpb.NewStruct(map[string]any{"badgarr_key": "", "silo_api_key": "", "server_url": server})
	if _, err := rt.Configure(context.Background(), &pluginv1.ConfigureRequest{Config: []*pluginv1.ConfigEntry{{Key: "setup", Value: setup}}}); err != nil {
		t.Fatal(err)
	}
}

// The sign-in belongs to the Silo that issued it: after the Silo address
// changes, its tokens go nowhere else, and the page says to sign in again.
func TestSessionBoundToSiloAddress(t *testing.T) {
	silo := newFakeSilo()
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	rt, store := newTestRuntime(t, srv.URL)
	ctx := context.Background()
	signIn(t, rt, silo)

	var sess SiloSession
	if err := json.Unmarshal([]byte(store.get(siloSessionKey)), &sess); err != nil || sess.Server != srv.URL {
		t.Fatalf("stored session %+v (%v), want server %s", sess, err, srv.URL)
	}
	old := rt.siloClient(ctx) // still aimed at the first Silo

	var other recorder
	otherSrv := other.server(t)
	setServerURL(t, rt, otherSrv.URL)
	client := rt.siloClient(ctx)
	if client.HasCredentials() || client.BaseURL != otherSrv.URL {
		t.Fatalf("client for the new address: %s, credentials %v", client.BaseURL, client.HasCredentials())
	}
	sl, _ := status(t, rt)
	if sl["method"] != "" || sl["ok"] != false || !strings.Contains(sl["message"].(string), "signed in to Silo at "+srv.URL) ||
		!strings.Contains(sl["message"].(string), "Press Connect to Silo to sign in again") {
		t.Fatalf("status after the address changed: %v", sl)
	}
	resp, out := call(t, rt, http.MethodGet, "/api/current", nil)
	if resp.GetStatusCode() != http.StatusPreconditionFailed || !strings.Contains(out["error"].(string), "sign in again") {
		t.Fatalf("current: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	// Even a client made with the session for the new address refuses.
	stray := &SiloClient{BaseURL: otherSrv.URL, Creds: rt.auth}
	if _, _, err := stray.StoredCardOverlays(ctx); !errors.Is(err, errOtherSilo) {
		t.Fatalf("stray client: %v", err)
	}
	if err := rt.auth.refreshNow(ctx, stray, sess.AccessToken); !errors.Is(err, errOtherSilo) {
		t.Fatalf("refresh at the new address: %v", err)
	}
	if got := other.requests(); len(got) != 0 {
		t.Fatalf("the new address saw: %q", got)
	}
	// A client made before the change still talks to the first Silo.
	if _, _, err := old.StoredCardOverlays(ctx); err != nil {
		t.Fatal(err)
	}

	// Back at the first address, the sign-in works again.
	setServerURL(t, rt, srv.URL)
	if !rt.siloClient(ctx).HasCredentials() {
		t.Fatal("the sign-in did not come back with its own address")
	}

	// Disconnect while the address points elsewhere signs out at the Silo
	// that issued the session, not at the new address.
	setServerURL(t, rt, otherSrv.URL)
	if resp, _ := call(t, rt, http.MethodPost, "/api/silo/disconnect", nil); resp.GetStatusCode() != http.StatusOK {
		t.Fatalf("disconnect: %d", resp.GetStatusCode())
	}
	if silo.counts().logouts != 1 || len(other.requests()) != 0 || rt.auth.Connected(ctx) {
		t.Fatalf("disconnect: %d logouts at the issuer, new address saw %q", silo.counts().logouts, other.requests())
	}
}

// A session saved by an older version has no address: it adopts the one
// Silo's host reports, so upgrading keeps the sign-in.
func TestSessionWithoutAddressAdoptsIt(t *testing.T) {
	silo := newFakeSilo()
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	rt, store := newTestRuntime(t, srv.URL)
	ctx := context.Background()
	silo.lock(func() { silo.access["legacy"] = true })
	legacy, _ := json.Marshal(SiloSession{AccessToken: "legacy", RefreshToken: "legacy-r", Expires: time.Now().Add(time.Hour), Account: "admin"})
	_ = store.Write(ctx, siloSessionKey, legacy)

	client := rt.siloClient(ctx)
	if !client.HasCredentials() || client.Method() != "session" {
		t.Fatal("an upgraded plug-in lost its sign-in")
	}
	var sess SiloSession
	if err := json.Unmarshal([]byte(store.get(siloSessionKey)), &sess); err != nil || sess.Server != srv.URL || sess.AccessToken != "legacy" {
		t.Fatalf("stored session %+v (%v)", sess, err)
	}
	if sl, _ := status(t, rt); sl["ok"] != true || silo.counts().lastAuth != "legacy" {
		t.Fatalf("status: %v, bearer %q", sl, silo.counts().lastAuth)
	}
}

// While the host has not said where Silo is, the plug-in falls back to
// 127.0.0.1:8090; an old session is used there but does not adopt it.
func TestSessionWithoutAddressKeepsItWhileUnsure(t *testing.T) {
	rt, store := newTestRuntime(t, "")
	rt.hostInfoFn = func(context.Context) (*runtimehost.HostInfo, error) { return nil, errors.New("not yet") }
	ctx := context.Background()
	legacy, _ := json.Marshal(SiloSession{AccessToken: "legacy", Expires: time.Now().Add(time.Hour)})
	_ = store.Write(ctx, siloSessionKey, legacy)

	if c := rt.siloClient(ctx); c.BaseURL != defaultServerURL || !c.HasCredentials() {
		t.Fatalf("fallback client: %s %v", c.BaseURL, c.HasCredentials())
	}
	if strings.Contains(store.get(siloSessionKey), `"server"`) {
		t.Fatalf("adopted a guessed address: %s", store.get(siloSessionKey))
	}
}

func TestSameSilo(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"http://127.0.0.1:8090", "http://127.0.0.1:8090/", true},
		{"http://127.0.0.1:8090", "http://localhost:8090", true},
		{"http://[::1]:8090", "http://127.0.0.1:8090", true},
		{"https://Silo.example.com", "https://silo.example.com:443", true},
		{"https://silo.example.com/silo", "https://silo.example.com/silo/", true},
		{"http://127.0.0.1:8090", "http://127.0.0.1:8091", false},
		{"http://127.0.0.1:8090", "https://127.0.0.1:8090", false},
		{"https://silo.example.com", "http://silo.example.com", false},
		{"https://silo.example.com", "https://evil.example.com", false},
		{"https://silo.example.com/a", "https://silo.example.com/b", false},
		{"http://192.168.1.5:8090", "http://127.0.0.1:8090", false},
		{"", "http://127.0.0.1:8090", false},
	} {
		if got := sameSilo(c.a, c.b); got != c.want {
			t.Errorf("sameSilo(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// A plain-http Silo address on another machine gets a warning in the Silo
// status; loopback and https addresses do not.
func TestPlainHTTPSiloWarning(t *testing.T) {
	for base, want := range map[string]bool{
		"http://192.168.1.5:8090": true, "http://silo.lan:8090": true, "HTTP://10.0.0.2": true,
		"http://127.0.0.1:8090": false, "http://localhost:8090": false, "http://[::1]:8090": false,
		"https://192.168.1.5:8090": false, "https://silo.example.com": false,
	} {
		if got := plainRemoteHTTP(base); got != want {
			t.Errorf("plainRemoteHTTP(%q) = %v, want %v", base, got, want)
		}
	}

	rt, _ := newTestRuntime(t, "")
	setServerURL(t, rt, "http://192.0.2.10:8090")
	sl, _ := status(t, rt)
	msg, _ := sl["message"].(string)
	if !strings.HasPrefix(msg, siloHTTPWarning("http://192.0.2.10:8090")) || !strings.HasSuffix(msg, notConnected) {
		t.Fatalf("message: %q", msg)
	}
}
