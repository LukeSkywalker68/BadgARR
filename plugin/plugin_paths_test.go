package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/hashicorp/go-hclog"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The error paths of the plug-in: what Silo, the website, storage and the
// page's API do when something goes wrong, and what the plug-in says then.

// ppStep is one scripted answer of a test server.
type ppStep func(w http.ResponseWriter)

func ppReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ppAnswer(status int, v any) ppStep {
	return func(w http.ResponseWriter) { ppReply(w, status, v) }
}

func ppRaw(status int, body string) ppStep {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// ppHangUp drops the connection without an answer.
func ppHangUp(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if conn, _, err := hj.Hijack(); err == nil {
			_ = conn.Close()
		}
	}
}

// ppCutShort promises a longer body than it sends, then drops the
// connection.
func ppCutShort(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: image/png\r\nContent-Length: 1000\r\n\r\nshort")
	_ = buf.Flush()
	_ = conn.Close()
}

// ppServe starts a server that is closed when the test ends.
func ppServe(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// ppClosedURL is the address of a server that is gone.
func ppClosedURL() string {
	srv := httptest.NewServer(http.NotFoundHandler())
	u := srv.URL
	srv.Close()
	return u
}

// ppKeyClient calls srv with the Silo API key "k".
func ppKeyClient(srv *httptest.Server) *SiloClient {
	return &SiloClient{BaseURL: srv.URL, Creds: APIKey("k"), HTTP: &http.Client{Timeout: 5 * time.Second}}
}

// ppFaults makes chosen requests to a wrapped (fake) Silo fail.
type ppFaults struct {
	mu   sync.Mutex
	fail map[string]int // "METHOD /path-prefix" -> status
}

func (f *ppFaults) set(key string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail == nil {
		f.fail = map[string]int{}
	}
	if status == 0 {
		delete(f.fail, key)
		return
	}
	f.fail[key] = status
}

func (f *ppFaults) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		code := 0
		for key, status := range f.fail {
			method, prefix, _ := strings.Cut(key, " ")
			if r.Method == method && strings.HasPrefix(r.URL.Path, prefix) {
				code = status
			}
		}
		f.mu.Unlock()
		if code != 0 {
			ppReply(w, code, map[string]any{"detail": fmt.Sprintf("injected %d", code)})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ppFakeSilo is a fake Silo with the API key "k" behind faults.
func ppFakeSilo(t *testing.T) (*fakeSilo, *ppFaults, *httptest.Server) {
	t.Helper()
	silo := newFakeSilo()
	silo.apiKey = "k"
	faults := &ppFaults{}
	srv := httptest.NewServer(faults.wrap(silo.handler()))
	t.Cleanup(srv.Close)
	return silo, faults, srv
}

// ppCreds are scripted credentials.
type ppCreds struct {
	mu           sync.Mutex
	n            int
	token        func(n int) (string, string, error) // n counts calls from 1
	unauthorized func() (bool, error)
	forbidden    func(profile string) (string, error)
}

func (c *ppCreds) Method() string { return "test" }

func (c *ppCreds) Token(context.Context, *SiloClient) (string, string, error) {
	c.mu.Lock()
	c.n++
	n := c.n
	c.mu.Unlock()
	return c.token(n)
}

func (c *ppCreds) Unauthorized(context.Context, *SiloClient, string) (bool, error) {
	if c.unauthorized == nil {
		return false, nil
	}
	return c.unauthorized()
}

func (c *ppCreds) Forbidden(_ context.Context, _ *SiloClient, profile string) (string, error) {
	if c.forbidden == nil {
		return "", nil
	}
	return c.forbidden(profile)
}

// ppReadFailStore is instance state whose reads can fail, as before the
// host connected the storage.
type ppReadFailStore struct {
	*memStore
	mu   sync.Mutex
	fail map[string]bool // keys whose reads fail; "*" fails every key
}

func (s *ppReadFailStore) Read(ctx context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	bad := s.fail[key] || s.fail["*"]
	s.mu.Unlock()
	if bad {
		return nil, false, errors.New("storage is not ready")
	}
	return s.memStore.Read(ctx, key)
}

func (s *ppReadFailStore) setFail(key string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail == nil {
		s.fail = map[string]bool{}
	}
	s.fail[key] = on
}

// ppConnectEnded waits until a's sign-in has ended and returns how.
func ppConnectEnded(t *testing.T, a *siloAuth) ConnectState {
	t.Helper()
	var st ConnectState
	eventually(t, "the sign-in to end", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.connect == nil || a.connect.finished.IsZero() {
			return false
		}
		st = a.connect.state
		return true
	})
	return st
}

// ppPairEnded waits until p's pairing has ended (and stays shown) and
// returns how.
func ppPairEnded(t *testing.T, p *pairer) PairState {
	t.Helper()
	var st PairState
	eventually(t, "the pairing to end", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.run == nil || p.run.finished.IsZero() {
			return false
		}
		st = p.run.state
		return true
	})
	return st
}

func ppPNGBytes(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(testPNG(t, color.RGBA{10, 20, 30, 255}), "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func ppErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ---------------------------------------------------------------- Silo client

func TestProblemTextAndAPIError(t *testing.T) {
	long := strings.Repeat("é", 310)
	for _, c := range []struct{ body, want string }{
		{`{"detail":" Not allowed ","title":"Forbidden"}`, "Not allowed"},
		{`{"detail":"","error":"invalid_token"}`, "invalid_token"},
		{`{"message":"slow down"}`, "slow down"},
		{`{"title":"Bad Gateway","status":502}`, "Bad Gateway"},
		{`{"detail":42}`, `{"detail":42}`},
		{"  plain text\n", "plain text"},
		{"", "(no details)"},
		{"  \n ", "(no details)"},
		{long, strings.Repeat("é", 300) + "…"},
	} {
		if got := problemText(c.body); got != c.want {
			t.Errorf("problemText(%.40q) = %.40q, want %.40q", c.body, got, c.want)
		}
	}
	err := fmt.Errorf("wrapped: %w", &apiError{http.StatusServiceUnavailable, `{"detail":"down for maintenance"}`})
	if err.Error() != "wrapped: Silo answered 503: down for maintenance" || statusOf(err) != 503 || statusOf(errors.New("x")) != 0 {
		t.Fatalf("api error %q, status %d", err, statusOf(err))
	}
}

func TestSiloProblemInPlainWords(t *testing.T) {
	for _, c := range []struct {
		err    error
		method string
		want   string
	}{
		{&apiError{401, ""}, "apikey", "Silo refused the Silo API key in the plug-in's settings. Check it, or clear it and press Connect to Silo."},
		{&apiError{401, ""}, "session", "Silo refused the plug-in's sign-in. Press Connect to Silo to sign in again."},
		{&apiError{403, ""}, "apikey", "Silo refused the Silo API key in the plug-in's settings: it must belong to an administrator."},
		{&apiError{403, ""}, "session", "Silo refused the plug-in: the account that approved the sign-in must be an administrator. Disconnect, then connect again and approve with an administrator account."},
		{fmt.Errorf("reading: %w", context.DeadlineExceeded), "apikey", "Silo did not answer in time."},
		{&apiError{500, `{"detail":"database is locked"}`}, "apikey", "Silo answered 500: database is locked."},
		{errors.New("already a sentence!"), "", "Already a sentence!"},
	} {
		if got := siloProblem(c.err, c.method); got != c.want {
			t.Errorf("siloProblem(%v, %s) = %q, want %q", c.err, c.method, got, c.want)
		}
	}
	for in, want := range map[string]string{"": "", "  ünicode ": "Ünicode.", "why?": "Why?", "more…": "More…"} {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every Silo call reads Silo's answers the documented ways, and says what
// went wrong when an answer is not one it can use.
func TestSiloClientAnswers(t *testing.T) {
	type runner func(ctx context.Context, c *SiloClient) (string, error)
	profiles := func(ctx context.Context, c *SiloClient) (string, error) {
		list, err := c.Profiles(ctx)
		var out []string
		for _, p := range list {
			out = append(out, fmt.Sprintf("%s:%s:%v", p.ID, p.Name, p.IsPrimary))
		}
		return strings.Join(out, ","), err
	}
	overlay := func(ctx context.Context, c *SiloClient) (string, error) {
		cfg, err := c.OverlayConfig(ctx)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d images, uploads %v", len(cfg.Images), cfg.ImageUploadsAvailable), nil
	}
	upload := func(ctx context.Context, c *SiloClient) (string, error) {
		return c.UploadImage(ctx, "BadgARR 4K", "4k.png", "image/png", []byte("\x89PNG\r\n\x1a\n"))
	}
	stored := func(ctx context.Context, c *SiloClient) (string, error) {
		doc, etag, err := c.StoredCardOverlays(ctx)
		return doc + "|" + etag, err
	}
	save := func(etag string) runner {
		return func(ctx context.Context, c *SiloClient) (string, error) {
			return "", c.SaveCardOverlays(ctx, `{"version":2}`, etag)
		}
	}
	del := func(ctx context.Context, c *SiloClient) (string, error) { return "", c.DeleteImage(ctx, "a b.png") }
	download := func(ctx context.Context, c *SiloClient) (string, error) {
		data, err := c.DownloadImage(ctx, "a.png")
		return string(data), err
	}
	catalog := func(ctx context.Context, c *SiloClient) (string, error) {
		cards, err := c.catalogCards(ctx, "movie", 3)
		var titles []string
		for _, cd := range cards {
			titles = append(titles, cd.Title)
		}
		return strings.Join(titles, ","), err
	}
	fileName := func(ctx context.Context, c *SiloClient) (string, error) { return c.fileName(ctx, "movie:x"), nil }

	const (
		getProfiles = "GET /api/v2/profiles"
		getOverlay  = "GET /api/v2/settings/overlay-config"
		postImage   = "POST /api/v2/admin/overlay-images"
		getSettings = "GET /api/v2/admin/settings"
		putSettings = "PUT /api/v2/admin/settings/defaults.card_overlays"
		delImage    = "DELETE /api/v2/admin/overlay-images/a b.png"
		getImage    = "GET /api/v2/overlay-images/a.png"
		getCatalog  = "GET /api/v2/catalog"
		getVersions = "GET /api/v2/catalog/items/movie:x/versions"
	)
	cases := []struct {
		name    string
		request string // what the client must send
		status  int
		body    string
		etag    string // ETag Silo answers with
		ifMatch string // If-Match the client must send
		run     runner
		want    string
		err     string // substring of the error; "" for none
		code    int    // statusOf the error
	}{
		{name: "profiles as a list", request: getProfiles, status: 200, body: `[{"id":7,"name":"Owner","is_primary":true},{"id":"8","name":"Kid"}]`, run: profiles, want: "7:Owner:true,8:Kid:false"},
		{name: "profiles under profiles", request: getProfiles, status: 200, body: `{"profiles":[{"id":"9","name":"Den","is_primary":true}]}`, run: profiles, want: "9:Den:true"},
		{name: "profiles refused", request: getProfiles, status: 500, body: `{"detail":"boom"}`, run: profiles, err: "Silo answered 500: boom", code: 500},
		{name: "profiles unreadable", request: getProfiles, status: 200, body: `{"items":"x"}`, run: profiles, err: "reading Silo's profiles"},
		{name: "overlay config refused", request: getOverlay, status: 502, body: `Bad gateway`, run: overlay, err: "Silo answered 502: Bad gateway", code: 502},
		{name: "overlay config unreadable", request: getOverlay, status: 200, body: `[]`, run: overlay, err: "reading overlay config"},
		{name: "overlay config", request: getOverlay, status: 200, body: `{"image_uploads_available":true,"images":[{"ref":"a"}]}`, run: overlay, want: "1 images, uploads true"},
		{name: "upload refused", request: postImage, status: 422, body: `{"detail":"bad type"}`, run: upload, err: "bad type", code: 422},
		{name: "upload answer wrapped", request: postImage, status: 201, body: `{"image":{"ref":"w.webp"}}`, run: upload, want: "w.webp"},
		{name: "upload without a ref", request: postImage, status: 201, body: `{"name":"x"}`, run: upload, err: "upload answered without an image ref"},
		{name: "upload answer not JSON", request: postImage, status: 200, body: `ok`, run: upload, err: "upload answered without an image ref"},
		{name: "settings refused", request: getSettings, status: 403, body: `{"title":"Forbidden"}`, run: stored, code: 403, err: "Forbidden"},
		{name: "settings unreadable", request: getSettings, status: 200, body: `"text"`, run: stored, err: "reading admin settings"},
		{name: "settings under values", request: getSettings, status: 200, etag: `"v1"`, body: `{"values":{"defaults.card_overlays":"{\"version\":2}","theme":"dark"}}`, run: stored, want: `{"version":2}|"v1"`},
		{name: "settings under settings", request: getSettings, status: 200, body: `{"settings":{"defaults.card_overlays":"D"}}`, run: stored, want: "D|"},
		{name: "settings at the top", request: getSettings, status: 200, body: `{"defaults.card_overlays":"T","count":5}`, run: stored, want: "T|"},
		{name: "no Poster badges stored", request: getSettings, status: 200, body: `{"theme":"dark"}`, run: stored, want: "|"},
		{name: "save with an etag", request: putSettings, status: 200, body: `{}`, ifMatch: `"e1"`, run: save(`"e1"`)},
		{name: "save without an etag", request: putSettings, status: 204, run: save("")},
		{name: "save conflict", request: putSettings, status: 412, ifMatch: `"e1"`, run: save(`"e1"`), err: "Silo's Poster badges changed while the plug-in was saving them"},
		{name: "save refused", request: putSettings, status: 500, body: `{"error":"disk full"}`, run: save(""), err: "Silo answered 500: disk full", code: 500},
		{name: "delete of a gone image", request: delImage, status: 404, run: del},
		{name: "delete", request: delImage, status: 200, run: del},
		{name: "delete refused", request: delImage, status: 409, body: `{"detail":"in use"}`, run: del, err: "in use", code: 409},
		{name: "download of a missing image", request: getImage, status: 404, run: download, code: 404, err: "Silo answered 404"},
		{name: "download", request: getImage, status: 200, body: "PNGDATA", run: download, want: "PNGDATA"},
		{name: "catalog refused", request: getCatalog, status: 500, run: catalog, code: 500, err: "Silo answered 500"},
		{name: "catalog unreadable", request: getCatalog, status: 200, body: `{"items":{}}`, run: catalog, err: "reading Silo's catalog"},
		{name: "catalog", request: getCatalog, status: 200, body: `{"items":[{"title":"Heat"},{"title":"Alien"}]}`, run: catalog, want: "Heat,Alien"},
		{name: "file name refused", request: getVersions, status: 500, run: fileName, want: ""},
		{name: "file name unreadable", request: getVersions, status: 200, body: `[`, run: fileName, want: ""},
		{name: "file name not shown", request: getVersions, status: 200, body: `{"versions":[{"id":"v1"},{"file_name":""}]}`, run: fileName, want: ""},
		{name: "file name", request: getVersions, status: 200, body: `{"versions":[{"id":"v1"},{"file_name":"Heat.mkv"}]}`, run: fileName, want: "Heat.mkv"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
				if got := r.Method + " " + r.URL.Path; got != c.request || r.Header.Get("Authorization") != "Bearer k" || r.Header.Get("If-Match") != c.ifMatch {
					ppReply(w, http.StatusTeapot, map[string]string{"detail": "unexpected request " + got + " If-Match " + r.Header.Get("If-Match")})
					return
				}
				if c.etag != "" {
					w.Header().Set("ETag", c.etag)
				}
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			})
			got, err := c.run(context.Background(), ppKeyClient(srv))
			switch {
			case c.err == "" && err != nil:
				t.Fatalf("error %v", err)
			case c.err != "" && !strings.Contains(ppErr(err), c.err):
				t.Fatalf("error %v, want %q", err, c.err)
			case c.code != 0 && statusOf(err) != c.code:
				t.Fatalf("status of %v: %d, want %d", err, statusOf(err), c.code)
			case c.err == "" && got != c.want:
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestSiloClientTransportFailures(t *testing.T) {
	ctx := context.Background()
	var none *SiloClient
	if none.HasCredentials() || none.Method() != "" {
		t.Fatal("a nil client has credentials")
	}
	if _, err := (&SiloClient{BaseURL: "http://127.0.0.1:1"}).OverlayConfig(ctx); !errors.Is(err, errNotConnected) {
		t.Fatalf("without credentials: %v", err)
	}
	// A Silo address that is not one.
	if _, err := (&SiloClient{BaseURL: "http://[::1", Creds: APIKey("k")}).OverlayConfig(ctx); err == nil || strings.Contains(err.Error(), "cannot reach") {
		t.Fatalf("bad address: %v", err)
	}
	// Nobody answers: the error names Silo's address but not the request.
	gone := ppClosedURL()
	_, err := (&SiloClient{BaseURL: gone, Creds: APIKey("k")}).OverlayConfig(ctx)
	if err == nil || !strings.HasPrefix(err.Error(), "cannot reach Silo at "+gone+": ") || strings.Contains(err.Error(), "overlay-config") {
		t.Fatalf("unreachable: %v", err)
	}
	// Silo hangs: the caller's deadline ends the call.
	hang := ppServe(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	_, err = ppKeyClient(hang).OverlayConfig(cctx)
	cancel()
	if err == nil || err.Error() != "Silo at "+hang.URL+" did not answer in time" {
		t.Fatalf("hanging Silo: %v", err)
	}
	// The answer is cut short.
	cut := ppServe(t, func(w http.ResponseWriter, r *http.Request) { ppCutShort(w) })
	if _, err := ppKeyClient(cut).DownloadImage(ctx, "a.png"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("cut answer: %v", err)
	}
	// A body that is not JSON is never sent.
	if _, _, err := ppKeyClient(cut).public(ctx, "/api/v2/auth/refresh", make(chan int)); err == nil {
		t.Fatal("unencodable body sent")
	}
}

func TestRetryAfterHeader(t *testing.T) {
	for _, c := range []struct {
		header  string
		attempt int
		want    time.Duration
	}{
		{"", 1, 2 * time.Second},
		{"", 3, 6 * time.Second},
		{"", 40, time.Minute},
		{"soon", 2, 4 * time.Second},
		{"-5", 1, 2 * time.Second},
		{"0", 1, 500 * time.Millisecond},
		{" 3 ", 1, 3250 * time.Millisecond},
		{"600", 1, time.Minute},
		{time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat), 1, 500 * time.Millisecond},
	} {
		if got := retryAfter(c.header, c.attempt); got != c.want {
			t.Errorf("retryAfter(%q, %d) = %v, want %v", c.header, c.attempt, got, c.want)
		}
	}
	if got := retryAfter(time.Now().Add(10*time.Second).UTC().Format(http.TimeFormat), 1); got < 9*time.Second || got > 10500*time.Millisecond {
		t.Errorf("an HTTP date 10s ahead waits %v", got)
	}
}

// How send retries: never an API key, a 401 once with a new token, a 429
// until the caller's deadline.
func TestSendRetries(t *testing.T) {
	ctx := context.Background()
	var hits atomic.Int32
	busy := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	_, err := ppKeyClient(busy).OverlayConfig(cctx)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || hits.Load() != 1 {
		t.Fatalf("rate-limited past the deadline: %v after %d requests", err, hits.Load())
	}

	if retry, err := APIKey("k").Unauthorized(ctx, nil, "k"); retry || err != nil {
		t.Fatalf("API key retried: %v %v", retry, err)
	}
	if next, err := APIKey("k").Forbidden(ctx, nil, ""); next != "" || err != nil {
		t.Fatalf("API key changed profile: %q %v", next, err)
	}
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		var n atomic.Int32
		srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) { n.Add(1); w.WriteHeader(code) })
		if _, err := ppKeyClient(srv).OverlayConfig(ctx); statusOf(err) != code || n.Load() != 1 {
			t.Fatalf("API key answered %d: %v after %d requests", code, err, n.Load())
		}
	}

	// After a 401 the new token is used; Profiles names no profile, not
	// even the one the new token comes with.
	var mu sync.Mutex
	var seen []string
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization")+"|"+r.Header.Get("X-Profile-Id"))
		n := len(seen)
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		ppReply(w, http.StatusOK, []map[string]any{{"id": 7, "is_primary": true}})
	})
	retry := func() (bool, error) { return true, nil }
	creds := &ppCreds{token: func(n int) (string, string, error) { return fmt.Sprintf("t%d", n), fmt.Sprintf("p%d", n), nil }, unauthorized: retry}
	list, err := (&SiloClient{BaseURL: srv.URL, Creds: creds}).Profiles(ctx)
	mu.Lock()
	got := strings.Join(seen, ",")
	seen = nil
	mu.Unlock()
	if err != nil || len(list) != 1 || got != "Bearer t1|,Bearer t2|" {
		t.Fatalf("profiles after a 401: %v %v, requests %s", list, err, got)
	}

	// A token that cannot be renewed after the 401 ends the call with why.
	creds = &ppCreds{token: func(n int) (string, string, error) {
		if n == 1 {
			return "t1", "", nil
		}
		return "", "", errors.New("renewal refused")
	}, unauthorized: retry}
	if _, err := (&SiloClient{BaseURL: srv.URL, Creds: creds}).OverlayConfig(ctx); ppErr(err) != "renewal refused" {
		t.Fatalf("renewal refused: %v", err)
	}

	// A 403 as the profile it was sent as is Silo's answer.
	var n403 atomic.Int32
	forbid := ppServe(t, func(w http.ResponseWriter, r *http.Request) { n403.Add(1); w.WriteHeader(http.StatusForbidden) })
	creds = &ppCreds{token: func(int) (string, string, error) { return "t", "7", nil }, forbidden: func(p string) (string, error) { return p, nil }}
	if _, err := (&SiloClient{BaseURL: forbid.URL, Creds: creds}).OverlayConfig(ctx); statusOf(err) != 403 || n403.Load() != 1 {
		t.Fatalf("403 as the same profile: %v after %d requests", err, n403.Load())
	}
}

// ---------------------------------------------------------------- downloads

func TestFetchURLFailures(t *testing.T) {
	withPrivateImages(t, true)
	big := bytes.Repeat([]byte("x"), 1<<20+1)
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nok"))
		case "/big.png":
			_, _ = w.Write(big)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/ftp":
			http.Redirect(w, r, "ftp://example.com/x.png", http.StatusFound)
		case "/cut.png":
			ppCutShort(w)
		default:
			http.NotFound(w, r)
		}
	})
	host := strings.TrimPrefix(srv.URL, "http://")
	ctx := context.Background()
	for _, c := range []struct {
		url   string
		limit int64
		err   string
	}{
		{"ftp://example.com/x.png", maxImageBytes, `not a web address: "ftp://example.com/x.png"`},
		{"https:///x.png", maxImageBytes, "not a web address"},
		{"http://%zz/x.png", maxImageBytes, "not a web address"},
		{srv.URL + "/missing.png", maxImageBytes, host + " answered 404"},
		{srv.URL + "/big.png", 1 << 20, "file is larger than 1 MiB"},
		{srv.URL + "/loop", maxImageBytes, "too many redirects"},
		{srv.URL + "/ftp", maxImageBytes, "redirect to a non-web address"},
		{srv.URL + "/cut.png", maxImageBytes, "unexpected EOF"},
	} {
		if data, err := fetchURL(ctx, c.url, c.limit); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("fetchURL(%q): %d bytes, %v; want %q", c.url, len(data), err, c.err)
		}
	}
	if data, err := fetchURL(ctx, " "+srv.URL+"/ok.png ", maxImageBytes); err != nil || string(data) != "\x89PNG\r\n\x1a\nok" {
		t.Fatalf("ok: %q %v", data, err)
	}

	for in, want := range map[string]string{
		"https://github.com/kometa/art/blob/main/badges/4k.png?raw=true": "https://raw.githubusercontent.com/kometa/art/main/badges/4k.png",
		"https://github.com/kometa/art":                                  "https://github.com/kometa/art",
		"https://github.com/kometa/art/tree/main/badges/4k.png":          "https://github.com/kometa/art/tree/main/badges/4k.png",
		"https://example.com/a/b/blob/main/x.png":                        "https://example.com/a/b/blob/main/x.png",
	} {
		u, _ := url.Parse(in)
		if got := rewriteGitHubBlob(u).String(); got != want {
			t.Errorf("rewriteGitHubBlob(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestFetchDialControl(t *testing.T) {
	withPrivateImages(t, false)
	if err := fetchDialControl("tcp", "no-port", nil); err == nil || errors.Is(err, errPrivateAddress) {
		t.Fatalf("address without a port: %v", err)
	}
	// A host name is never dialed unchecked (DNS gave no address here).
	if err := fetchDialControl("tcp", "badgarr.example:443", nil); !errors.Is(err, errPrivateAddress) {
		t.Fatalf("host name: %v", err)
	}
	for _, addr := range []string{"8.8.8.8:443", "[2606:4700:4700::1111]:443"} {
		if err := fetchDialControl("tcp", addr, nil); err != nil {
			t.Fatalf("public %s: %v", addr, err)
		}
	}
	setAllowPrivateImages(true)
	if err := fetchDialControl("tcp", "127.0.0.1:80", nil); err != nil {
		t.Fatalf("private address allowed by the setting: %v", err)
	}
}

// ---------------------------------------------------------------- sign-in

// Each way Silo can end a device sign-in, and what the page shows then.
func TestSignInPollOutcomes(t *testing.T) {
	past := time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)
	soon := 150 * time.Millisecond
	cases := []struct {
		name    string
		expiry  time.Duration
		steps   []ppStep // poll answers in order; the last repeats
		state   string
		message string
		gap     time.Duration // least time between the first two polls
	}{
		{"unknown code", time.Minute, []ppStep{ppRaw(404, "")}, stateFailed, "Silo no longer knows this sign-in. Press Connect to Silo to start again.", 0},
		{"refused", time.Minute, []ppStep{ppAnswer(403, map[string]any{"detail": "device sign-in is turned off"})}, stateFailed, "Silo refused the sign-in: device sign-in is turned off", 0},
		{"approved without tokens", time.Minute, []ppStep{ppAnswer(200, map[string]any{"status": "approved"})}, stateFailed, "Silo approved the sign-in but sent no tokens. Press Connect to Silo to try again.", 0},
		{"expired in Silo", time.Minute, []ppStep{ppAnswer(200, map[string]any{"status": "expired"})}, stateExpired, codeExpired, 0},
		{"handed out already", time.Minute, []ppStep{ppAnswer(200, map[string]any{"status": "consumed"})}, stateFailed, "Silo already handed out this sign-in. Press Connect to Silo to start again.", 0},
		{"canceled in Silo", time.Minute, []ppStep{ppAnswer(200, map[string]any{"status": "canceled"})}, stateFailed, "The sign-in was canceled in Silo. Press Connect to Silo to start again.", 0},
		{"pending past its expiry", time.Minute, []ppStep{ppAnswer(200, map[string]any{"status": "pending", "expires_at": past})}, stateExpired, codeExpired, 0},
		{"server errors until expiry", soon, []ppStep{ppRaw(503, "")}, stateExpired, codeExpired, 0},
		{"unreadable answers until expiry", soon, []ppStep{ppRaw(200, "not json")}, stateExpired, codeExpired, 0},
		{"unreachable until expiry", soon, []ppStep{ppHangUp}, stateExpired, codeExpired, 0},
		{"unknown status until expiry", soon, []ppStep{ppAnswer(200, map[string]any{"status": "thinking"})}, stateExpired, codeExpired, 0},
		{"slow down, then denied", time.Minute, []ppStep{
			ppAnswer(200, map[string]any{"status": "pending", "poll_after": 1}),
			ppAnswer(200, map[string]any{"status": "denied"}),
		}, stateDenied, "The sign-in was denied in Silo. Press Connect to Silo to try again.", 900 * time.Millisecond},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expires := time.Now().Add(c.expiry)
			var mu sync.Mutex
			var polls []time.Time
			srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v2/auth/device/start":
					ppReply(w, http.StatusCreated, map[string]any{"device_code": "dc-1", "user_code": "1234-5678", "expires_at": expires.UTC().Format(time.RFC3339Nano)})
				case "/api/v2/auth/device/poll":
					mu.Lock()
					i := len(polls)
					polls = append(polls, time.Now())
					mu.Unlock()
					c.steps[min(i, len(c.steps)-1)](w)
				default:
					w.WriteHeader(http.StatusNoContent)
				}
			})
			ctx := context.Background()
			a := testAuth(newFlakyStore())
			t.Cleanup(func() { a.Cancel(context.Background()) })
			if _, err := a.Connect(ctx, &SiloClient{BaseURL: srv.URL}); err != nil {
				t.Fatal(err)
			}
			st := ppConnectEnded(t, a)
			if st.State != c.state || st.Message != c.message || a.Connected(ctx) {
				t.Fatalf("ended %q %q (connected %v)", st.State, st.Message, a.Connected(ctx))
			}
			if shown := a.ConnectState(); shown == nil || shown.State != c.state {
				t.Fatalf("shown: %+v", shown)
			}
			if c.gap > 0 {
				mu.Lock()
				defer mu.Unlock()
				if len(polls) < 2 || polls[1].Sub(polls[0]) < c.gap {
					t.Fatalf("polls %v, want them %v apart", polls, c.gap)
				}
			}
		})
	}
}

// What Connect to Silo answers when Silo does not start a sign-in.
func TestConnectStartAnswers(t *testing.T) {
	const noDevice = "This Silo server does not offer device sign-in; update Silo to a version that does."
	const noCode = "Silo started a sign-in without a code; try again."
	for _, c := range []struct {
		name  string
		reply ppStep
		want  string
	}{
		{"no device sign-in", ppRaw(404, ""), noDevice},
		{"method not allowed", ppRaw(405, ""), noDevice},
		{"rate limited", ppRaw(429, ""), "Silo is limiting sign-ins right now; try again in a minute."},
		{"server error", ppAnswer(500, map[string]any{"detail": "database is locked"}), "Silo did not start a sign-in: Silo answered 500: database is locked."},
		{"no user code", ppAnswer(201, map[string]any{"device_code": "dc-1"}), noCode},
		{"not JSON", ppRaw(200, "<html>"), noCode},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) { c.reply(w) })
			rt, _ := newTestRuntime(t, srv.URL)
			resp, out := call(t, rt, http.MethodPost, "/api/silo/connect", nil)
			if resp.GetStatusCode() != http.StatusBadGateway || out["error"] != c.want || rt.auth.ConnectState() != nil {
				t.Fatalf("connect: %d %s", resp.GetStatusCode(), resp.GetBody())
			}
		})
	}

	gone := ppClosedURL()
	rt, _ := newTestRuntime(t, gone)
	if resp, out := call(t, rt, http.MethodPost, "/api/silo/connect", nil); resp.GetStatusCode() != http.StatusBadGateway ||
		!strings.HasPrefix(fmt.Sprint(out["error"]), "Cannot reach Silo at "+gone) {
		t.Fatalf("unreachable Silo: %d %s", resp.GetStatusCode(), resp.GetBody())
	}

	// A code without an expiry lasts 15 minutes; Cancel withdraws it.
	var canceled atomic.Value
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v2/auth/device/start":
			ppReply(w, http.StatusCreated, map[string]any{"device_code": "dc-9", "user_code": "1234-5678"})
		case "/api/v2/auth/device/poll":
			ppReply(w, http.StatusOK, map[string]any{"status": "pending"})
		case "/api/v2/auth/device/cancel":
			canceled.Store(body["device_code"])
		}
	})
	rt, _ = newTestRuntime(t, srv.URL)
	resp, out := call(t, rt, http.MethodPost, "/api/silo/connect", nil)
	exp, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(out["expiresAt"]))
	if resp.GetStatusCode() != http.StatusOK || out["code"] != "12345678" || time.Until(exp) < 14*time.Minute || time.Until(exp) > 16*time.Minute {
		t.Fatalf("connect: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	if resp, out := call(t, rt, http.MethodPost, "/api/silo/cancel", nil); resp.GetStatusCode() != http.StatusOK || out["message"] != "Sign-in canceled." {
		t.Fatalf("cancel: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	if rt.auth.ConnectState() != nil || canceled.Load() != "dc-9" {
		t.Fatalf("after cancel: %+v, withdrawn %v", rt.auth.ConnectState(), canceled.Load())
	}
}

// Connect to Silo after a sign-in failed starts a new one.
func TestConnectReplacesFinishedSignIn(t *testing.T) {
	var mu sync.Mutex
	starts := 0
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v2/auth/device/start":
			mu.Lock()
			starts++
			n := starts
			mu.Unlock()
			ppReply(w, http.StatusCreated, map[string]any{"device_code": fmt.Sprintf("dc-%d", n), "user_code": fmt.Sprintf("1111-000%d", n), "expires_in": 900})
		case "/api/v2/auth/device/poll":
			if body["device_code"] == "dc-1" {
				ppReply(w, http.StatusOK, map[string]any{"status": "denied"})
				return
			}
			ppReply(w, http.StatusOK, map[string]any{"status": "pending"})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	ctx := context.Background()
	a := testAuth(newFlakyStore())
	t.Cleanup(func() { a.Cancel(context.Background()) })
	c := &SiloClient{BaseURL: srv.URL}
	if _, err := a.Connect(ctx, c); err != nil {
		t.Fatal(err)
	}
	if st := ppConnectEnded(t, a); st.State != stateDenied {
		t.Fatalf("first sign-in: %+v", st)
	}
	st, err := a.Connect(ctx, c)
	if err != nil || st.UserCode != "1111-0002" || st.Code != "11110002" || st.State != statePending {
		t.Fatalf("second sign-in: %+v %v", st, err)
	}
	if cur := a.ConnectState(); cur == nil || cur.UserCode != "1111-0002" || cur.State != statePending {
		t.Fatalf("shown: %+v", cur)
	}
}

// A Cancel while a poll is under way: the poll's answer is dropped.
func TestSignInCancelWhilePolling(t *testing.T) {
	g := newGate()
	var withdrawn atomic.Int32
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/device/start":
			ppReply(w, http.StatusCreated, map[string]any{"device_code": "dc-1", "user_code": "1234-5678", "expires_in": 900})
		case "/api/v2/auth/device/poll":
			g.wait()
			ppReply(w, http.StatusOK, map[string]any{"status": "approved", "tokens": map[string]any{"access_token": "late", "refresh_token": "r"}})
		case "/api/v2/auth/device/cancel":
			withdrawn.Add(1)
		}
	})
	t.Cleanup(g.release)
	ctx := context.Background()
	a := testAuth(newFlakyStore())
	if _, err := a.Connect(ctx, &SiloClient{BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, g.arrived, "the poll")
	a.Cancel(ctx)
	g.release()
	if a.ConnectState() != nil || a.Connected(ctx) || withdrawn.Load() != 1 {
		t.Fatalf("after cancel: %+v connected %v, withdrawn %d", a.ConnectState(), a.Connected(ctx), withdrawn.Load())
	}
}

// Renewing the token: what each answer of Silo does to the sign-in.
func TestRefreshFailures(t *testing.T) {
	var mu sync.Mutex
	var answer ppStep
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/auth/refresh" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		fn := answer
		mu.Unlock()
		fn(w)
	})
	setAnswer := func(fn ppStep) { mu.Lock(); answer = fn; mu.Unlock() }
	c := &SiloClient{BaseURL: srv.URL}
	ctx := context.Background()
	signedIn := func(a *siloAuth, expires time.Time) {
		a.update(ctx, func(*SiloSession) *SiloSession {
			return &SiloSession{AccessToken: "a1", RefreshToken: "r1", Expires: expires, Server: srv.URL}
		})
	}
	const busy = "Silo could not renew the plug-in's sign-in just now; it tries again shortly"
	const noToken = "Silo renewed the plug-in's sign-in without a token"
	for _, tc := range []struct {
		name   string
		answer ppStep
		err    string
		kept   bool
	}{
		{"busy", ppRaw(503, ""), busy, true},
		{"rate limited", ppRaw(429, ""), busy, true},
		{"server error", ppAnswer(500, map[string]any{"detail": "oops"}), "Silo answered 500: oops", true},
		{"no token", ppAnswer(200, map[string]any{}), noToken, true},
		{"not JSON", ppRaw(200, "<html>"), noToken, true},
		{"signed out", ppRaw(401, ""), sessionEnded, false},
	} {
		a := testAuth(newFlakyStore())
		setAnswer(tc.answer)
		signedIn(a, time.Now().Add(-time.Second)) // expired: the old token is no use
		if _, _, err := a.Token(ctx, c); ppErr(err) != tc.err || a.Connected(ctx) != tc.kept {
			t.Errorf("%s: %v, connected %v", tc.name, err, a.Connected(ctx))
		}
		if !tc.kept {
			if _, _, err := a.Token(ctx, c); ppErr(err) != sessionEnded || a.Ended() != sessionEnded {
				t.Errorf("%s: after the end: %v (%q)", tc.name, err, a.Ended())
			}
		}
	}

	// Without a session there is no token.
	if _, _, err := testAuth(newFlakyStore()).Token(ctx, c); !errors.Is(err, errNotConnected) {
		t.Fatalf("no session: %v", err)
	}
	// Silo unreachable while the token has expired.
	gone := ppClosedURL()
	a := testAuth(newFlakyStore())
	a.update(ctx, func(*SiloSession) *SiloSession {
		return &SiloSession{AccessToken: "a1", RefreshToken: "r1", Expires: time.Now().Add(-time.Second), Server: gone}
	})
	if _, _, err := a.Token(ctx, &SiloClient{BaseURL: gone}); !strings.HasPrefix(ppErr(err), "cannot reach Silo at "+gone) {
		t.Fatalf("unreachable: %v", err)
	}

	// A token that is due but still valid is used while Silo is busy.
	a = testAuth(newFlakyStore())
	setAnswer(ppRaw(503, ""))
	signedIn(a, time.Now().Add(30*time.Second))
	if tok, _, err := a.Token(ctx, c); tok != "a1" || err != nil {
		t.Fatalf("due token: %q %v", tok, err)
	}

	// A session without a refresh token ends at the first 401.
	a = testAuth(newFlakyStore())
	a.update(ctx, func(*SiloSession) *SiloSession { return &SiloSession{AccessToken: "a1", Server: srv.URL} })
	if retry, err := a.Unauthorized(ctx, c, "a1"); retry || !errors.Is(err, errSessionEnded) || a.Connected(ctx) {
		t.Fatalf("no refresh token: %v %v", retry, err)
	}

	// A token without a lifetime is never renewed ahead.
	a = testAuth(newFlakyStore())
	setAnswer(ppAnswer(200, map[string]any{"access_token": "a2", "refresh_token": "r2"}))
	signedIn(a, time.Now().Add(-time.Second))
	if tok, _, err := a.Token(ctx, c); tok != "a2" || err != nil {
		t.Fatalf("renewed: %q %v", tok, err)
	}
	if s := a.session(ctx); !s.Expires.IsZero() || s.Renewed.IsZero() || s.RefreshToken != "r2" || s.due() {
		t.Fatalf("renewed session: %+v", s)
	}

	// The caller's deadline does not cut a refresh short: it finishes and is
	// saved in the background.
	g := newGate()
	t.Cleanup(g.release)
	setAnswer(func(w http.ResponseWriter) {
		g.wait()
		ppReply(w, http.StatusOK, map[string]any{"access_token": "a2", "refresh_token": "r2", "expires_in": 3600})
	})
	a = testAuth(newFlakyStore())
	signedIn(a, time.Now().Add(time.Hour))
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	err := a.refresh(cctx, c, "a1")
	cancel()
	if ppErr(err) != "Silo did not renew the plug-in's sign-in in time; it tries again shortly" {
		t.Fatalf("slow refresh: %v", err)
	}
	g.release()
	eventually(t, "the late refresh to be kept", func() bool { s := a.session(ctx); return s != nil && s.AccessToken == "a2" })

	// A new sign-in made while a refresh ran is not overwritten by it.
	g2 := newGate()
	t.Cleanup(g2.release)
	setAnswer(func(w http.ResponseWriter) {
		g2.wait()
		ppReply(w, http.StatusOK, map[string]any{"access_token": "late", "refresh_token": "rlate", "expires_in": 3600})
	})
	a = testAuth(newFlakyStore())
	signedIn(a, time.Now().Add(time.Hour))
	done := make(chan error, 1)
	go func() { done <- a.refreshNow(ctx, c, "a1") }()
	waitFor(t, g2.arrived, "the refresh")
	a.update(ctx, func(*SiloSession) *SiloSession {
		return &SiloSession{AccessToken: "n1", RefreshToken: "rn1", Server: srv.URL}
	})
	g2.release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s := a.session(ctx); s.AccessToken != "n1" || s.RefreshToken != "rn1" {
		t.Fatalf("the newer sign-in was replaced: %+v", s)
	}
}

// After a 403 the sign-in looks for the primary profile, and only gives a
// new one to retry as.
func TestForbiddenLooksUpThePrimaryProfile(t *testing.T) {
	var mu sync.Mutex
	var answer ppStep
	lookups := 0
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lookups++
		fn := answer
		mu.Unlock()
		fn(w)
	})
	ctx := context.Background()
	store := newFlakyStore()
	a := testAuth(store)
	c := &SiloClient{BaseURL: srv.URL, Creds: a}
	if id, err := a.Forbidden(ctx, c, ""); id != "" || err != nil || lookups != 0 {
		t.Fatalf("without a session: %q %v (%d lookups)", id, err, lookups)
	}
	a.update(ctx, func(*SiloSession) *SiloSession {
		return &SiloSession{AccessToken: "a1", RefreshToken: "r1", Server: srv.URL}
	})
	for _, tc := range []struct {
		name   string
		answer ppStep
		sent   string
	}{
		{"profiles refused", ppRaw(500, ""), ""},
		{"primary already sent", ppAnswer(200, []map[string]any{{"id": "7", "is_primary": true}}), "7"},
		{"no primary", ppAnswer(200, []map[string]any{{"id": "8"}}), ""},
		{"primary without an id", ppAnswer(200, []map[string]any{{"id": "", "is_primary": true}}), ""},
	} {
		mu.Lock()
		answer = tc.answer
		mu.Unlock()
		if id, err := a.Forbidden(ctx, c, tc.sent); id != "" || err != nil {
			t.Errorf("%s: %q %v", tc.name, id, err)
		}
	}
	// The primary profile is used even while storage refuses to save it.
	mu.Lock()
	answer = ppAnswer(200, map[string]any{"items": []map[string]any{{"id": 7, "is_primary": true}}})
	mu.Unlock()
	store.setFail(siloSessionKey, true)
	if id, err := a.Forbidden(ctx, c, ""); id != "7" || err != nil {
		t.Fatalf("primary: %q %v", id, err)
	}
	if s := a.session(ctx); s.ProfileID != "7" || !a.dirty {
		t.Fatalf("session %+v, dirty %v", s, a.dirty)
	}
}

// The sign-in and its storage: storage not ready, unreadable, refusing
// writes.
func TestAuthStateStorage(t *testing.T) {
	ctx := context.Background()
	rs := &ppReadFailStore{memStore: &memStore{m: map[string][]byte{}}}
	if err := writeJSON(ctx, rs.memStore, siloSessionKey, SiloSession{AccessToken: "a1", RefreshToken: "r1"}); err != nil {
		t.Fatal(err)
	}
	rs.setFail("*", true)
	a := testAuth(rs)
	if a.Connected(ctx) || a.loaded {
		t.Fatal("a session while storage cannot be read")
	}
	rs.setFail("*", false)
	if s := a.session(ctx); s == nil || s.AccessToken != "a1" {
		t.Fatalf("session once storage is ready: %+v", s)
	}
	if testAuth(&memStore{m: map[string][]byte{siloSessionKey: []byte("not json")}}).Connected(ctx) {
		t.Fatal("an unreadable stored session counts")
	}

	// A session saved without its Silo address adopts the address, and
	// saves it once storage takes it.
	fs := newFlakyStore()
	b := testAuth(fs)
	b.update(ctx, func(*SiloSession) *SiloSession { return &SiloSession{AccessToken: "a1"} })
	fs.setFail(siloSessionKey, true)
	if !b.usableAt(ctx, "http://127.0.0.1:8090", true) || b.session(ctx).Server != "http://127.0.0.1:8090" || !b.dirty {
		t.Fatalf("adopted: %+v dirty %v", b.session(ctx), b.dirty)
	}
	fs.setFail(siloSessionKey, false)
	b.session(ctx)
	if !strings.Contains(fs.get(siloSessionKey), "127.0.0.1:8090") {
		t.Fatalf("stored %q", fs.get(siloSessionKey))
	}

	// An approved sign-in counts even when storage refuses it.
	fs2 := newFlakyStore()
	fs2.setFail("*", true)
	d := testAuth(fs2)
	connected := 0
	d.onConnected = func() { connected++ }
	run := &connectRun{cancel: func() {}}
	d.mu.Lock()
	d.connect = run
	d.mu.Unlock()
	d.signedIn(run, &SiloSession{AccessToken: "x", Account: "admin"})
	if !d.Connected(ctx) || d.ConnectState() != nil || connected != 1 || !d.dirty {
		t.Fatalf("signed in: connected %v, state %+v, callbacks %d, dirty %v", d.Connected(ctx), d.ConnectState(), connected, d.dirty)
	}

	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"http://silo.lan", "http://silo.lan:80", true},
		{"https://silo.lan/", "https://SILO.lan:443", true},
		{"http://silo.lan", "https://silo.lan", false},
		{"http://silo.lan:8080", "http://silo.lan", false},
	} {
		if got := sameSilo(c.a, c.b); got != c.want {
			t.Errorf("sameSilo(%s, %s) = %v", c.a, c.b, got)
		}
	}

	// A run that was replaced changes nothing when it ends.
	e := testAuth(newFlakyStore())
	var stoppedA, stoppedB bool
	runA := &connectRun{state: ConnectState{State: statePending, ExpiresAt: time.Now().Add(time.Minute)}, cancel: func() { stoppedA = true }}
	runB := &connectRun{state: ConnectState{State: statePending, ExpiresAt: time.Now().Add(time.Minute)}, cancel: func() { stoppedB = true }}
	e.mu.Lock()
	e.connect = runB
	e.mu.Unlock()
	e.setRunState(runA, stateOpened, time.Now().Add(time.Hour))
	e.finish(runA, stateFailed, "old run")
	if !stoppedA || runA.state.State != statePending || !runA.finished.IsZero() {
		t.Fatalf("replaced run: %+v stopped %v", runA.state, stoppedA)
	}
	e.finish(runB, "", "")
	if !stoppedB || e.ConnectState() != nil {
		t.Fatalf("finished run still shown: %+v", e.ConnectState())
	}
	// A failure is shown for a while, then no more.
	e.mu.Lock()
	e.connect = &connectRun{state: ConnectState{State: stateDenied}, finished: time.Now().Add(-failedShown - time.Minute), cancel: func() {}}
	e.mu.Unlock()
	if e.ConnectState() != nil {
		t.Fatal("an old failure is still shown")
	}
}

// ---------------------------------------------------------------- pairing

func TestPairStartAnswers(t *testing.T) {
	for _, c := range []struct {
		name  string
		reply ppStep
		want  string // {site} is the website's address
	}{
		{"not a BadgARR website", ppRaw(404, ""), "No BadgARR website answered at {site}; check the address (it is the address you open BadgARR at)."},
		{"method not allowed", ppRaw(405, ""), "No BadgARR website answered at {site}; check the address (it is the address you open BadgARR at)."},
		{"rate limited", ppRaw(429, ""), "BadgARR asked the plug-in to slow down; try again in a minute."},
		{"refused with a reason", ppAnswer(403, map[string]string{"error": "pairing is turned off"}), "BadgARR at {site} did not start pairing: pairing is turned off."},
		{"refused without one", ppRaw(503, ""), "BadgARR at {site} did not start pairing: it answered 503."},
	} {
		t.Run(c.name, func(t *testing.T) {
			site := ppServe(t, func(w http.ResponseWriter, r *http.Request) { c.reply(w) })
			rt, _ := newTestRuntime(t, "")
			resp, out := call(t, rt, http.MethodPost, "/api/badgarr/pair", map[string]string{"url": site.URL})
			if want := strings.ReplaceAll(c.want, "{site}", site.URL); resp.GetStatusCode() != http.StatusBadGateway || out["error"] != want || rt.pair.State() != nil {
				t.Fatalf("pair: %d %s, want %q", resp.GetStatusCode(), resp.GetBody(), want)
			}
		})
	}

	ctx := context.Background()
	rt, _ := newTestRuntime(t, "")
	html := ppServe(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "<html>") })
	if _, err := rt.pair.Start(ctx, html.URL); ppErr(err) != "the website at "+html.URL+" did not answer like BadgARR; check the address" {
		t.Fatalf("not a BadgARR answer: %v", err)
	}
	// On the page the address keeps its lower-case "http://".
	if resp, out := call(t, rt, http.MethodPost, "/api/badgarr/pair", map[string]string{"url": html.URL}); resp.GetStatusCode() != http.StatusBadGateway ||
		out["error"] != "The website at "+html.URL+" did not answer like BadgARR; check the address." {
		t.Fatalf("not a BadgARR answer on the page: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	gone := ppClosedURL()
	if resp, out := call(t, rt, http.MethodPost, "/api/badgarr/pair", map[string]string{"url": gone}); resp.GetStatusCode() != http.StatusBadGateway ||
		!strings.HasPrefix(fmt.Sprint(out["error"]), "Cannot reach BadgARR at "+gone+": ") {
		t.Fatalf("unreachable website: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	if resp, out := call(t, rt, http.MethodPost, "/api/badgarr/pair", nil); resp.GetStatusCode() != http.StatusBadRequest || !strings.HasPrefix(fmt.Sprint(out["error"]), "Bad request") {
		t.Fatalf("no body: %d %s", resp.GetStatusCode(), resp.GetBody())
	}

	// The website hears the server's name only from an API host; a code
	// without an expiry lasts 15 minutes.
	var mu sync.Mutex
	var got badgekit.PairStartRequest
	site := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pair/start" {
			var body badgekit.PairStartRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			got = body
			mu.Unlock()
			ppReply(w, http.StatusCreated, badgekit.PairStart{DeviceCode: "pdc", UserCode: "1234-5678"})
			return
		}
		ppReply(w, http.StatusOK, badgekit.PairPoll{Status: badgekit.PairPending})
	})
	for _, c := range []struct {
		info       *runtimehost.HostInfo
		name, silo string
	}{
		{&runtimehost.HostInfo{HostName: "Worker 3", HostRole: "worker", PublicBaseURL: " https://silo.example/ "}, "Silo", "https://silo.example"},
		{nil, "Silo", ""},
	} {
		rt, _ := newTestRuntime(t, "")
		info := c.info
		rt.hostInfoFn = func(context.Context) (*runtimehost.HostInfo, error) {
			if info == nil {
				return nil, errors.New("no host")
			}
			return info, nil
		}
		t.Cleanup(rt.pair.Cancel)
		st, err := rt.pair.Start(ctx, site.URL)
		mu.Lock()
		sent := got
		mu.Unlock()
		if err != nil || sent.Name != c.name || sent.Silo != c.silo || sent.Plugin != "0.9.0" || st.VerifyURL != site.URL+"/#/pair?code=12345678" ||
			time.Until(st.ExpiresAt) < 14*time.Minute || time.Until(st.ExpiresAt) > 16*time.Minute {
			t.Fatalf("start: %+v %v, sent %+v", st, err, sent)
		}
		rt.pair.Cancel()
	}
}

// Each way the website can end a pairing, and what the page shows then.
func TestPairPollOutcomes(t *testing.T) {
	link := "http://badgarr.test/sync/" + badgekit.SyncTokenPrefix + "paired"
	approved := ppAnswer(200, badgekit.PairPoll{Status: badgekit.PairApproved, Link: link, Server: "Den", Profile: "Prism"})
	const expired = "The code expired before anyone approved it. Pair again to get a new one."
	future := time.Now().Add(15 * time.Minute)
	cases := []struct {
		name    string
		expires time.Time
		steps   []ppStep
		state   string // "": paired
		message string
		gap     time.Duration // least time between the first two polls
		polls   int           // -1: any
	}{
		{"unknown request", future, []ppStep{ppRaw(404, "")}, stateFailed, "The BadgARR website no longer knows this pairing request. Pair again.", 0, -1},
		{"approved without a usable link", future, []ppStep{ppAnswer(200, badgekit.PairPoll{Status: badgekit.PairApproved, Link: "https://badgarr.test/not-a-sync-link"})}, stateFailed, "BadgARR approved the pairing but sent no usable sync link. Pair again.", 0, -1},
		{"expired", future, []ppStep{ppAnswer(200, badgekit.PairPoll{Status: badgekit.PairExpired})}, stateExpired, expired, 0, -1},
		{"handed out already", future, []ppStep{ppAnswer(200, badgekit.PairPoll{Status: badgekit.PairConsumed})}, stateFailed, "The BadgARR website already handed out this pairing's link. Pair again.", 0, -1},
		{"long past its expiry", time.Now().Add(-pairCollectFor - time.Minute), []ppStep{approved}, stateExpired, expired, 0, 0},
		{"hiccups, then approved", future, []ppStep{ppRaw(500, ""), ppRaw(200, "<html>"), ppHangUp, ppAnswer(200, badgekit.PairPoll{Status: badgekit.PairPending}), approved}, "", "", 0, 5},
		{"slow down, then approved", future, []ppStep{func(w http.ResponseWriter) {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		}, approved}, "", "", 450 * time.Millisecond, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var mu sync.Mutex
			var polls []time.Time
			site := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/pair/start":
					ppReply(w, http.StatusCreated, badgekit.PairStart{DeviceCode: "pdc", UserCode: "1234-5678", ExpiresAt: c.expires})
				case "/pair/poll":
					mu.Lock()
					i := len(polls)
					polls = append(polls, time.Now())
					mu.Unlock()
					c.steps[min(i, len(c.steps)-1)](w)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			})
			rt, _ := newTestRuntime(t, "")
			t.Cleanup(rt.pair.Cancel)
			ctx := context.Background()
			if _, err := rt.pair.Start(ctx, site.URL); err != nil {
				t.Fatal(err)
			}
			if c.state == "" {
				eventually(t, "the link", func() bool { l, _ := rt.syncer.link(ctx); return l == link && rt.pair.State() == nil })
				if st := rt.syncer.Status(ctx); st.Source != sourcePaired || st.Server != "Den" || st.Profile != "Prism" || st.BadgarrURL != site.URL {
					t.Fatalf("paired: %+v", st)
				}
			} else {
				st := ppPairEnded(t, rt.pair)
				if st.State != c.state || st.Message != c.message || st.BadgarrURL != site.URL {
					t.Fatalf("ended: %+v", st)
				}
				if l, _ := rt.syncer.link(ctx); l != "" {
					t.Fatalf("link kept: %q", l)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if c.polls >= 0 && len(polls) != c.polls {
				t.Fatalf("%d polls, want %d", len(polls), c.polls)
			}
			if c.gap > 0 && polls[1].Sub(polls[0]) < c.gap {
				t.Fatalf("polls %v apart, want %v", polls[1].Sub(polls[0]), c.gap)
			}
		})
	}
}

// A link the website handed out is kept in memory even when storage
// refuses it; a Cancel while a poll is under way keeps nothing.
func TestPairingKeepsLinkAndCancels(t *testing.T) {
	link := "http://badgarr.test/sync/" + badgekit.SyncTokenPrefix + "kept"
	g := newGate()
	var gated atomic.Bool
	site := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pair/start":
			ppReply(w, http.StatusCreated, badgekit.PairStart{DeviceCode: "pdc", UserCode: "1234-5678", ExpiresAt: time.Now().Add(time.Minute)})
		case "/pair/poll":
			if gated.Load() {
				g.wait()
			}
			ppReply(w, http.StatusOK, badgekit.PairPoll{Status: badgekit.PairApproved, Link: link})
		}
	})
	t.Cleanup(g.release)
	ctx := context.Background()
	rt, _ := newTestRuntime(t, "")
	var mu sync.Mutex
	var kept pairedLink
	rt.pair.approved = func(_ context.Context, l pairedLink) error {
		mu.Lock()
		kept = l
		mu.Unlock()
		return errors.New("storage is down")
	}
	if _, err := rt.pair.Start(ctx, site.URL); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the pairing", func() bool { return rt.pair.State() == nil })
	mu.Lock()
	if kept.Link != link || kept.URL != site.URL || kept.Paired.IsZero() {
		t.Errorf("kept %+v", kept)
	}
	mu.Unlock()

	rt2, _ := newTestRuntime(t, "")
	gated.Store(true)
	if _, err := rt2.pair.Start(ctx, site.URL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, g.arrived, "the poll")
	rt2.pair.Cancel()
	g.release()
	if l, _ := rt2.syncer.link(ctx); l != "" || rt2.pair.State() != nil {
		t.Fatalf("after cancel: link %q, state %+v", l, rt2.pair.State())
	}

	// A failed pairing is shown for a while, then no more.
	rt2.pair.mu.Lock()
	rt2.pair.run = &pairRun{state: PairState{State: stateFailed}, finished: time.Now().Add(-failedShown - time.Minute), cancel: func() {}}
	rt2.pair.mu.Unlock()
	if rt2.pair.State() != nil {
		t.Fatal("an old failure is still shown")
	}
}

// ---------------------------------------------------------------- page API

func TestRoutesForAdminsOnly(t *testing.T) {
	ctx := context.Background()
	rt, _ := newTestRuntime(t, "http://127.0.0.1:1")
	for _, h := range []map[string]string{nil, {"X-Silo-User-Id": "2", "X-Silo-User-Role": "user"}, {"X-Silo-User-Id": "x", "X-Silo-User-Role": "admin"}} {
		resp, err := rt.routes().Handle(ctx, &pluginv1.HandleHTTPRequest{Method: http.MethodGet, Path: "/api/status", Headers: h})
		var out map[string]string
		_ = json.Unmarshal(resp.GetBody(), &out)
		if err != nil || resp.GetStatusCode() != http.StatusForbidden || out["error"] != "Administrators only." {
			t.Fatalf("headers %v: %d %s", h, resp.GetStatusCode(), resp.GetBody())
		}
	}
	for _, c := range []struct {
		method, path string
		status       int
		err          string
	}{
		{"GET", "/assets/missing.js", 404, "Not found."},
		{"GET", "/assets/../plugin.html", 404, "Not found."},
		{"GET", "/api/poster-image/first", 404, "No such poster."},
		{"GET", "/api/jobs/nope", 404, "No such sync job (the plug-in may have restarted)."},
		{"DELETE", "/api/status", 404, "Not found."},
		{"POST", "/api/current", 404, "Not found."},
		{"GET", "/api/badgarr/pair", 404, "Not found."},
	} {
		if resp, out := call(t, rt, c.method, c.path, nil); resp.GetStatusCode() != int32(c.status) || out["error"] != c.err {
			t.Errorf("%s %s: %d %s", c.method, c.path, resp.GetStatusCode(), resp.GetBody())
		}
	}
	for _, path := range []string{"/", ""} {
		if resp, _ := call(t, rt, http.MethodGet, path, nil); resp.GetStatusCode() != http.StatusOK || resp.GetHeaders()["Content-Type"] != "text/html; charset=utf-8" {
			t.Errorf("page %q: %d %v", path, resp.GetStatusCode(), resp.GetHeaders())
		}
	}
	// The licences of what the plug-in includes, Silo's SDK among them.
	if resp, _ := call(t, rt, http.MethodGet, "/licenses", nil); resp.GetStatusCode() != http.StatusOK || resp.GetHeaders()["Content-Type"] != "text/plain; charset=utf-8" ||
		!strings.Contains(string(resp.GetBody()), "github.com/Silo-Server/silo-plugin-sdk") {
		t.Errorf("licences: %d %v", resp.GetStatusCode(), resp.GetHeaders())
	}
	entries, err := fs.ReadDir(uiFS, "ui/assets")
	if err != nil || len(entries) == 0 {
		t.Fatalf("assets: %v", err)
	}
	if resp, _ := call(t, rt, http.MethodGet, "/assets/"+entries[0].Name(), nil); resp.GetStatusCode() != http.StatusOK || resp.GetHeaders()["Cache-Control"] != "public, max-age=31536000, immutable" {
		t.Fatalf("asset %s: %d %v", entries[0].Name(), resp.GetStatusCode(), resp.GetHeaders())
	}

	if m, err := rt.GetManifest(ctx, &pluginv1.GetManifestRequest{}); err != nil || m.GetManifest() != rt.manifest {
		t.Fatalf("manifest: %v", err)
	}
	// An entry without a value sets nothing.
	configure(t, rt, "k", "")
	if _, err := rt.Configure(ctx, &pluginv1.ConfigureRequest{Config: []*pluginv1.ConfigEntry{{Key: "setup"}}}); err != nil || rt.settings() != (settings{}) {
		t.Fatalf("settings after an empty entry: %+v %v", rt.settings(), err)
	}
}

// The page loads Silo's badge images through the plug-in; anything else is
// refused.
func TestBadgeImageRoute(t *testing.T) {
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/api/v2/overlay-images/") {
		case "photo.jpg":
			_, _ = w.Write(jpg.Bytes())
		case "note.txt":
			_, _ = w.Write([]byte("just text"))
		case "broken.png":
			ppReply(w, http.StatusInternalServerError, map[string]string{"detail": "disk error"})
		default:
			ppReply(w, http.StatusNotFound, map[string]string{"detail": "no such image"})
		}
	})
	rt, _ := newTestRuntime(t, srv.URL)
	if resp, out := call(t, rt, http.MethodGet, "/api/badge-image/photo.jpg", nil); resp.GetStatusCode() != http.StatusPreconditionFailed || out["error"] != notConnected {
		t.Fatalf("not connected: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	configure(t, rt, "k", "")
	for _, c := range []struct {
		ref    string
		status int
		err    string
	}{
		{"photo.jpg", 200, ""},
		{"note.txt", 502, "Silo sent something that is not a badge image."},
		{"broken.png", 502, "Silo answered 500: disk error."},
		{"gone.png", 404, "Silo has no such badge image."},
		{"..", 404, "Not found."},
		{"a%2Fb.png", 404, "Not found."},
		{"", 404, "Not found."},
		{strings.Repeat("a", 257), 404, "Not found."},
	} {
		resp, out := call(t, rt, http.MethodGet, "/api/badge-image/"+c.ref, nil)
		if resp.GetStatusCode() != int32(c.status) || (c.err != "" && out["error"] != c.err) {
			t.Errorf("%.20s: %d %s", c.ref, resp.GetStatusCode(), resp.GetBody())
		}
		if c.status == 200 && (resp.GetHeaders()["Content-Type"] != "image/jpeg" || !bytes.Equal(resp.GetBody(), jpg.Bytes())) {
			t.Errorf("%s: %v", c.ref, resp.GetHeaders())
		}
	}
}

// The Silo half of the status: problems with the library, the account and
// the address.
func TestStatusSiloChecks(t *testing.T) {
	ctx := context.Background()
	t.Run("no image storage", func(t *testing.T) {
		srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/settings/overlay-config":
				ppReply(w, 200, map[string]any{"image_uploads_available": false, "images": []map[string]string{{"ref": "a.png"}}})
			case "/api/v2/admin/settings":
				ppReply(w, 200, map[string]string{})
			}
		})
		rt, _ := newTestRuntime(t, srv.URL)
		configure(t, rt, "k", "")
		if sl, _ := status(t, rt); sl["ok"] != false || sl["images"] != float64(1) ||
			sl["message"] != "This Silo server has no storage for badge images, so the plug-in cannot upload badges." {
			t.Fatalf("status: %v", sl)
		}
	})
	t.Run("API key of a non-administrator", func(t *testing.T) {
		srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/settings/overlay-config" {
				ppReply(w, 200, map[string]any{"image_uploads_available": true, "images": []map[string]string{{"ref": "a.png"}, {"ref": "b.png"}}})
				return
			}
			w.WriteHeader(http.StatusForbidden)
		})
		rt, _ := newTestRuntime(t, srv.URL)
		configure(t, rt, "k", "")
		if sl, _ := status(t, rt); sl["ok"] != false || sl["images"] != float64(2) ||
			sl["message"] != "Silo refused the Silo API key in the plug-in's settings: it must belong to an administrator." {
			t.Fatalf("status: %v", sl)
		}
	})
	t.Run("plain http on another machine", func(t *testing.T) {
		silo := newFakeSilo()
		silo.apiKey = "k"
		srv := httptest.NewServer(silo.handler())
		defer srv.Close()
		rt, _ := newTestRuntime(t, srv.URL)
		// silo.lan is the fake Silo: every connection goes to it.
		addr := srv.Listener.Addr().String()
		tr := &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		}}
		defer tr.CloseIdleConnections()
		rt.siloHTTP = &http.Client{Timeout: 5 * time.Second, Transport: tr}
		configureSetup(t, rt, map[string]any{"silo_api_key": "k", "server_url": "http://silo.lan:8090/"})
		want := siloHTTPWarning("http://silo.lan:8090")
		if sl, _ := status(t, rt); sl["ok"] != true || sl["server"] != "http://silo.lan:8090" || sl["message"] != want {
			t.Fatalf("with an API key: %v", sl)
		}
		configureSetup(t, rt, map[string]any{"server_url": "http://silo.lan:8090"})
		if sl, _ := status(t, rt); sl["ok"] != false || sl["message"] != want+" "+notConnected {
			t.Fatalf("not connected: %v", sl)
		}
	})
	t.Run("sign-in ended during the check", func(t *testing.T) {
		silo := newFakeSilo()
		srv := httptest.NewServer(silo.handler())
		defer srv.Close()
		rt, _ := newTestRuntime(t, srv.URL)
		rt.auth.update(ctx, func(*SiloSession) *SiloSession {
			return &SiloSession{AccessToken: "revoked", RefreshToken: "revoked", Expires: time.Now().Add(time.Hour), Account: "admin", Server: srv.URL}
		})
		if sl, _ := status(t, rt); sl["method"] != "" || sl["ok"] != false || sl["account"] != "" || sl["message"] != sessionEnded {
			t.Fatalf("status: %v", sl)
		}
		if silo.counts().refreshes != 1 {
			t.Fatalf("%d refreshes", silo.counts().refreshes)
		}
	})
}

// Routes that call Silo or storage answer 502 with why when that fails.
func TestRouteFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("poster", func(t *testing.T) {
		srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
			ppReply(w, http.StatusInternalServerError, map[string]string{"detail": "catalog offline"})
		})
		rt, _ := newTestRuntime(t, srv.URL)
		configure(t, rt, "k", "")
		if resp, out := call(t, rt, http.MethodGet, "/api/poster", nil); resp.GetStatusCode() != http.StatusBadGateway || out["error"] != "Silo answered 500: catalog offline." {
			t.Fatalf("poster: %d %s", resp.GetStatusCode(), resp.GetBody())
		}
	})
	t.Run("disconnect", func(t *testing.T) {
		m, err := publicmanifest.Load(manifestJSON)
		if err != nil {
			t.Fatal(err)
		}
		store := newFlakyStore()
		rt := newRuntime(m, store, hclog.NewNullLogger())
		gone := ppClosedURL()
		rt.hostInfoFn = func(context.Context) (*runtimehost.HostInfo, error) {
			return &runtimehost.HostInfo{InternalBaseURL: gone}, nil
		}
		rt.auth.update(ctx, func(*SiloSession) *SiloSession {
			return &SiloSession{AccessToken: "a1", RefreshToken: "r1", Server: gone}
		})
		store.setFail(siloSessionKey, true)
		resp, out := call(t, rt, http.MethodPost, "/api/silo/disconnect", nil)
		if resp.GetStatusCode() != http.StatusBadGateway || out["error"] != sentence(errDisconnectNotSaved.Error()) || rt.auth.Connected(ctx) {
			t.Fatalf("disconnect: %d %s", resp.GetStatusCode(), resp.GetBody())
		}
	})
	t.Run("unlink", func(t *testing.T) {
		rt, store := newTestRuntime(t, "http://127.0.0.1:1")
		fs := &writeFailStore{stateStore: store}
		rt.syncer.store = fs
		if err := rt.syncer.SetPaired(ctx, pairedLink{Link: "https://badgarr.example/sync/bgr_x", URL: "https://badgarr.example"}); err != nil {
			t.Fatal(err)
		}
		fs.fail.Store(true)
		if resp, out := call(t, rt, http.MethodPost, "/api/badgarr/unlink", nil); resp.GetStatusCode() != http.StatusBadGateway ||
			!strings.Contains(fmt.Sprint(out["error"]), "could not be removed from Silo's storage") {
			t.Fatalf("unlink: %d %s", resp.GetStatusCode(), resp.GetBody())
		}
	})
}

// Before the host connects, the plug-in guesses Silo's address and has no
// storage; a host that stops answering keeps its last info.
func TestWithoutTheHost(t *testing.T) {
	ctx := context.Background()
	rt, _ := newTestRuntime(t, "")
	rt.hostInfoFn = nil
	if rt.hostInfo(ctx) != nil {
		t.Fatal("host info without a host")
	}
	if c := rt.siloClient(ctx); c.BaseURL != defaultServerURL || c.HasCredentials() {
		t.Fatalf("client without a host: %s", c.BaseURL)
	}
	calls := 0
	rt.hostInfoFn = func(context.Context) (*runtimehost.HostInfo, error) {
		calls++
		if calls == 1 {
			return &runtimehost.HostInfo{InternalBaseURL: "http://127.0.0.1:9"}, nil
		}
		return nil, errors.New("host gone")
	}
	first := rt.hostInfo(ctx)
	rt.hostMu.Lock()
	rt.hostAt = time.Now().Add(-2 * hostInfoFor)
	rt.hostMu.Unlock()
	if again := rt.hostInfo(ctx); first == nil || again != first || calls != 2 {
		t.Fatalf("host info after the host stopped answering: %v (%d calls)", again, calls)
	}

	if _, _, err := (hostStore{}).Read(ctx, siloSessionKey); !errors.Is(err, errNoHost) {
		t.Fatalf("read: %v", err)
	}
	if err := (hostStore{}).Write(ctx, siloSessionKey, []byte("{}")); !errors.Is(err, errNoHost) {
		t.Fatalf("write: %v", err)
	}
	if err := writeJSON(ctx, &memStore{m: map[string][]byte{}}, "x", make(chan int)); err == nil {
		t.Fatal("unencodable state written")
	}
	var v map[string]any
	if found, err := readJSON(ctx, &memStore{m: map[string][]byte{"x": []byte("{oops")}}, "x", &v); found || err != nil {
		t.Fatalf("unreadable state: %v %v", found, err)
	}
}

func TestLoadManifestForThisBinary(t *testing.T) {
	old := version
	version = "v9.8.7"
	t.Cleanup(func() { version = old })
	m, err := loadManifest()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if m.GetVersion() != "9.8.7" || m.GetChecksum() != hex.EncodeToString(sum[:]) || len(m.GetSupportedPlatforms()) == 0 || m.GetPluginId() != "community.badgarr" {
		t.Fatalf("manifest: version %q checksum %q platforms %v", m.GetVersion(), m.GetChecksum(), m.GetSupportedPlatforms())
	}
}

// ---------------------------------------------------------------- library

func TestReadBadgeSettings(t *testing.T) {
	ctx := context.Background()
	silo, faults, srv := ppFakeSilo(t)
	small, err := normalizeBadgeScaled(badge(t, 120, 40, 0, color.NRGBA{0, 0, 0, 0}, false), 0.8)
	if err != nil {
		t.Fatal(err)
	}
	silo.images["pp-settings-a.png"], silo.names["pp-settings-a.png"] = small, "BadgARR Prism: 4K"
	silo.images["pp-settings-b.png"], silo.names["pp-settings-b.png"] = small, "BadgARR Prism: 1080p"
	silo.stored = `{"version":2,"preset":"pill","items":{"resolution":{"valueImages":{"2160p":"pp-settings-a.png","1080p":"pp-settings-b.png"}}},"style":{"size":0.75}}`
	client := ppKeyClient(srv)

	bs, err := ReadBadgeSettings(ctx, client)
	if err != nil || bs.Preset != "pill" || bs.Size != 0.75 || bs.ImageScale != 0.8 || bs.Level != 0.6 || bs.ValueImages != 2 ||
		bs.MinSize != badgekit.MinLevel || bs.MaxSize != badgekit.MaxLevel || bs.Metrics["fontSize"] != 10 || bs.Metrics["paddingBlock"] != 4 {
		t.Fatalf("settings: %+v %v", bs, err)
	}
	// Without the image library the stored settings still show.
	faults.set("GET /api/v2/settings/overlay-config", 500)
	if bs, err := ReadBadgeSettings(ctx, client); err != nil || bs.ImageScale != 1 || bs.Level != 0.75 {
		t.Fatalf("without the library: %+v %v", bs, err)
	}
	faults.set("GET /api/v2/settings/overlay-config", 0)
	// An unknown preset is measured as classic.
	silo.lock(func() { silo.stored = `{"preset":"neon"}` })
	if bs, err := ReadBadgeSettings(ctx, client); err != nil || bs.Preset != "neon" || bs.Level != 1 || bs.Metrics["fontSize"] != 10 || bs.Metrics["paddingBlock"] != 2 {
		t.Fatalf("unknown preset: %+v %v", bs, err)
	}
	faults.set("GET /api/v2/admin/settings", 500)
	if _, err := ReadBadgeSettings(ctx, client); statusOf(err) != 500 {
		t.Fatalf("settings refused: %v", err)
	}
	faults.set("GET /api/v2/admin/settings", 0)
	silo.lock(func() { silo.stored = `{"items":` })
	if _, err := ReadBadgeSettings(ctx, client); !strings.Contains(ppErr(err), "not valid JSON") {
		t.Fatalf("unreadable document: %v", err)
	}
	if _, err := currentImageScale(ctx, client); !strings.Contains(ppErr(err), "not valid JSON") {
		t.Fatalf("scale of an unreadable document: %v", err)
	}

	for _, scale := range []float64{0, -1} {
		bs := BadgeSettings{Level: 1.2, Size: 1.2, ImageScale: 1}
		bs.withScale(scale)
		if bs.Level != 1.2 || bs.ImageScale != 1 {
			t.Errorf("withScale(%v): %+v", scale, bs)
		}
	}
}

// Measuring stops after maxMeasured downloads; images Silo cannot send or
// that are not images do not vote.
func TestDocImageScaleMeasuresAFew(t *testing.T) {
	ctx := context.Background()
	silo := newFakeSilo()
	silo.apiKey = "k"
	small, err := normalizeBadgeScaled(badge(t, 120, 40, 0, color.NRGBA{0, 0, 0, 0}, false), 0.8)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{}
	for i := 1; i <= 8; i++ {
		ref := fmt.Sprintf("pp-measure-%d.png", i)
		silo.names[ref] = "BadgARR Prism: " + ref
		switch {
		case i <= 2: // listed, but Silo cannot send it
		case i == 3:
			silo.images[ref] = []byte("not an image")
		default:
			silo.images[ref] = small
		}
		values[fmt.Sprintf("k%d", i)] = ref
	}
	var downloads atomic.Int32
	h := silo.handler()
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v2/overlay-images/") {
			downloads.Add(1)
		}
		h.ServeHTTP(w, r)
	})
	client := ppKeyClient(srv)
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"items": map[string]any{"resolution": map[string]any{"valueImages": values}}}
	if scale, n := docImageScale(ctx, client, cfg.Images, doc); scale != 0.8 || n != 3 || downloads.Load() != maxMeasured {
		t.Fatalf("scale %v from %d votes, %d downloads", scale, n, downloads.Load())
	}
}

func TestListLibraryAndDeleteImages(t *testing.T) {
	ctx := context.Background()
	silo, faults, srv := ppFakeSilo(t)
	silo.images["pp-old.webp"], silo.names["pp-old.webp"] = []byte("old"), "BadgARR 4K"
	silo.images["pp-new.webp"], silo.names["pp-new.webp"] = []byte("new"), "BadgARR Prism: DV"
	silo.images["pp-mine.webp"], silo.names["pp-mine.webp"] = []byte("mine"), "My own logo"
	silo.stored = `{"version":2,"items":{"resolution":{"enabled":true,"valueImages":{"2160p":"pp-old.webp"}},"my_badge":{"image":"pp-old.webp"},"broken":"not an object"}}`
	client := ppKeyClient(srv)

	lib, err := ListLibrary(ctx, client)
	if err != nil || lib.Total != 3 || lib.Unused != 1 || lib.LibraryMax != maxLibrarySize || len(lib.Packs) != 2 {
		t.Fatalf("library: %+v %v", lib, err)
	}
	prism, earlier := lib.Packs[0], lib.Packs[1]
	if n := prism.Images[0]; prism.Name != "Prism" || prism.Used != 0 || len(prism.Images) != 1 || n.Badge != "DV" ||
		n.URL != "/api/v2/overlay-images/pp-new.webp" || n.UsedBy == nil || len(n.UsedBy) != 0 || n.Target != "" {
		t.Fatalf("Prism: %+v", prism)
	}
	if o := earlier.Images[0]; earlier.Name != "Earlier imports" || earlier.Used != 1 || o.Badge != "4K" ||
		strings.Join(o.UsedBy, "; ") != "Resolution: 2160p; my_badge: icon" || o.Target != "resolution|2160p" {
		t.Fatalf("earlier imports: %+v", earlier)
	}
	if refs, err := UnusedImages(ctx, client); err != nil || strings.Join(refs, ",") != "pp-new.webp" {
		t.Fatalf("unused: %v %v", refs, err)
	}

	// The selection is checked first.
	if _, err := DeleteImages(ctx, client, nil); ppErr(err) != "nothing selected to delete" {
		t.Fatalf("nothing selected: %v", err)
	}
	if _, err := DeleteImages(ctx, client, []string{"pp-mine.webp"}); ppErr(err) != "image pp-mine.webp is not one this plug-in imported" {
		t.Fatalf("someone else's image: %v", err)
	}
	// An image in use leaves the Poster badges first.
	msg, err := DeleteImages(ctx, client, []string{"pp-old.webp"})
	if err != nil || msg != "Deleted 1 image and removed 2 badge values from the Poster badges." {
		t.Fatalf("delete: %q %v", msg, err)
	}
	items := silo.doc(t)["items"].(map[string]any)
	if _, ok := items["resolution"].(map[string]any)["valueImages"]; ok || items["my_badge"].(map[string]any)["image"] != nil || items["broken"] != "not an object" {
		t.Fatalf("document after delete: %v", items)
	}
	silo.lock(func() {
		if _, ok := silo.images["pp-old.webp"]; ok {
			t.Error("pp-old.webp kept")
		}
		if _, ok := silo.images["pp-mine.webp"]; !ok {
			t.Error("someone else's image deleted")
		}
	})
	// Silo refuses a delete: what was done is said, with why.
	faults.set("DELETE /api/v2/admin/overlay-images/", 500)
	msg, err = DeleteImages(ctx, client, []string{"pp-new.webp"})
	if msg != "Deleted 0 images." || ppErr(err) != "Deleted 0 images. 1 could not be deleted: Silo answered 500: injected 500" {
		t.Fatalf("refused delete: %q %v", msg, err)
	}
	faults.set("DELETE /api/v2/admin/overlay-images/", 0)
	if err := (&SiloClient{BaseURL: ppClosedURL(), Creds: APIKey("k")}).DeleteImage(ctx, "x.png"); err == nil {
		t.Fatal("delete with Silo gone")
	}

	// Nothing is deleted when Silo cannot be read or the badges not saved.
	for _, fault := range []string{"GET /api/v2/settings/overlay-config", "GET /api/v2/admin/settings"} {
		faults.set(fault, 502)
		if _, err := DeleteImages(ctx, client, []string{"pp-new.webp"}); statusOf(err) != 502 {
			t.Errorf("%s: delete %v", fault, err)
		}
		if _, err := ListLibrary(ctx, client); statusOf(err) != 502 {
			t.Errorf("%s: list %v", fault, err)
		}
		if _, err := UnusedImages(ctx, client); statusOf(err) != 502 {
			t.Errorf("%s: unused %v", fault, err)
		}
		faults.set(fault, 0)
	}
	silo.lock(func() { silo.stored = `{"items":{"hdr":{"valueImages":{"DV":"pp-new.webp"}}}}` })
	faults.set("PUT /api/v2/admin/settings/", 500)
	if _, err := DeleteImages(ctx, client, []string{"pp-new.webp"}); statusOf(err) != 500 {
		t.Fatalf("save refused: %v", err)
	}
	faults.set("PUT /api/v2/admin/settings/", 0)
	silo.lock(func() { silo.stored = `{"items":` })
	if _, err := DeleteImages(ctx, client, []string{"pp-new.webp"}); !strings.Contains(ppErr(err), "not valid JSON") {
		t.Fatalf("unreadable document: %v", err)
	}
	if _, err := ListLibrary(ctx, client); !strings.Contains(ppErr(err), "not valid JSON") {
		t.Fatalf("list with an unreadable document: %v", err)
	}
	silo.lock(func() {
		if _, ok := silo.images["pp-new.webp"]; !ok {
			t.Error("pp-new.webp deleted although the badges could not be saved")
		}
	})
}

// What Silo shows now: every value with an image in the library, the
// badge's known values first; unknown places and images are left out.
func TestReadCurrentShowsEveryValue(t *testing.T) {
	ctx := context.Background()
	silo, _, srv := ppFakeSilo(t)
	for _, ref := range []string{"pp-cur-a.png", "pp-cur-b.png", "pp-cur-c.png", "pp-cur-logo.png"} {
		silo.images[ref], silo.names[ref] = []byte("x"), "My image "+ref
	}
	silo.stored = `{"version":2,"items":{"resolution":{"enabled":true,"valueImages":{"zz-custom":"pp-cur-c.png","2160p":"pp-cur-a.png","aa-custom":"pp-cur-b.png","1080p":"pp-gone.png"}},` +
		`"rating_imdb":{"enabled":true,"position":"nowhere","image":"pp-gone.png"},"rating_tmdb":{"enabled":false,"position":"right-edge","image":"pp-cur-logo.png"}}}`
	client := ppKeyClient(srv)
	cur, err := ReadCurrent(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	res := cur.Badges[0]
	var keys []string
	for _, v := range res.Values {
		keys = append(keys, v.Key+"="+v.Image)
	}
	if res.ID != "resolution" || !res.Enabled || strings.Join(keys, ",") != "2160p=api/badge-image/pp-cur-a.png,aa-custom=api/badge-image/pp-cur-b.png,zz-custom=api/badge-image/pp-cur-c.png" {
		t.Fatalf("resolution: %+v", res)
	}
	imdb, tmdb := cur.Ratings[0], cur.Ratings[1]
	if !imdb.Enabled || imdb.Position != "left-edge" || imdb.Image != "" {
		t.Fatalf("imdb: %+v", imdb)
	}
	if tmdb.Enabled || tmdb.Position != "right-edge" || tmdb.Image != "api/badge-image/pp-cur-logo.png" {
		t.Fatalf("tmdb: %+v", tmdb)
	}

	silo.lock(func() { silo.stored = `{"items":` })
	if _, err := ReadCurrent(ctx, client); !strings.Contains(ppErr(err), "not valid JSON") {
		t.Fatalf("unreadable document: %v", err)
	}
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", "")
	if resp, out := call(t, rt, http.MethodGet, "/api/current", nil); resp.GetStatusCode() != http.StatusPreconditionFailed ||
		!strings.HasPrefix(fmt.Sprint(out["error"]), "The stored Poster badges setting is not valid JSON: ") {
		t.Fatalf("current: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
}

// ---------------------------------------------------------------- applying

func TestRunApplyStopsEarly(t *testing.T) {
	ctx := context.Background()
	silo, faults, srv := ppFakeSilo(t)
	var puts atomic.Int32
	counted := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts.Add(1)
		}
		faults.wrap(silo.handler()).ServeHTTP(w, r)
	})
	_ = srv
	client := ppKeyClient(counted)
	one := ApplyRequest{Apply: badgekit.Apply{PackName: "Prism", Assignments: []badgekit.Assignment{
		{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: testPNG(t, color.RGBA{200, 0, 0, 255})},
	}}}
	broken := ApplyRequest{Apply: one.Apply}
	broken.Assignments = []badgekit.Assignment{{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: "data:image/png;base64,!!!"}}

	// Nothing to do: nothing is read or written.
	if res, err := runApply(ctx, client, ApplyRequest{}, newJob(), nil); err != nil || res.summary != "" || res.shown != nil || puts.Load() != 0 {
		t.Fatalf("empty profile: %+v %v", res, err)
	}
	faults.set("GET /api/v2/settings/overlay-config", 500)
	if _, err := runApply(ctx, client, one, newJob(), nil); statusOf(err) != 500 {
		t.Fatalf("library refused: %v", err)
	}
	faults.set("GET /api/v2/settings/overlay-config", 0)
	noStorage := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		ppReply(w, http.StatusOK, map[string]any{"image_uploads_available": false})
	})
	if _, err := runApply(ctx, ppKeyClient(noStorage), one, newJob(), nil); ppErr(err) != "this Silo server has no storage for badge images (image_uploads_available is false)" {
		t.Fatalf("no storage: %v", err)
	}
	big := one
	big.ImageScale = 1.5
	if _, err := runApply(ctx, client, big, newJob(), nil); ppErr(err) != "image scale 1.50 is outside 0.40 to 1.00" {
		t.Fatalf("scale: %v", err)
	}
	// A sync whose link changed writes nothing.
	stale := func(func() error) error { return errStale }
	if _, err := runApply(ctx, client, one, newJob(), stale); !errors.Is(err, errStale) || silo.counts().uploads != 0 || puts.Load() != 0 {
		t.Fatalf("stale: %v, %d uploads, %d writes", err, silo.counts().uploads, puts.Load())
	}
	// No image could be uploaded: nothing is written, and the job says why.
	job := newJob()
	res, err := runApply(ctx, client, broken, job, nil)
	if ppErr(err) != "no badge image could be uploaded, so nothing was changed" || len(res.skipped) != 1 || !strings.HasPrefix(res.skipped[0], "4K: unreadable inline image") ||
		len(job.Log) != 1 || !strings.HasPrefix(job.Log[0], "Skipped 4K: unreadable inline image") || puts.Load() != 0 {
		t.Fatalf("broken image: %+v %v, log %v", res, err, job.Log)
	}
	faults.set("GET /api/v2/admin/settings", 500)
	if _, err := runApply(ctx, client, one, newJob(), nil); statusOf(err) != 500 || puts.Load() != 0 {
		t.Fatalf("settings refused: %v", err)
	}
	faults.set("GET /api/v2/admin/settings", 0)
	silo.lock(func() { silo.stored = "{bad" })
	if _, err := runApply(ctx, client, one, newJob(), nil); !strings.Contains(ppErr(err), "not valid JSON") || puts.Load() != 0 {
		t.Fatalf("unreadable document: %v", err)
	}

	// A full library is warned about; the apply goes on (Silo reuses an
	// image it has).
	full, _, fullSrv := ppFakeSilo(t)
	for i := 0; i < maxLibrarySize; i++ {
		ref := fmt.Sprintf("pp-full-%03d.png", i)
		full.images[ref], full.names[ref] = []byte("x"), "Other "+ref
	}
	job = newJob()
	res, err = runApply(ctx, ppKeyClient(fullSrv), one, job, nil)
	want := "Warning: Silo's image library holds 256 of 256 images; uploading 1 more may hit the limit (images already in the library are reused)."
	if err != nil || res.applied != 1 || len(job.Log) == 0 || job.Log[0] != want || full.counts().uploads != 1 {
		t.Fatalf("full library: %+v %v, log %v", res, err, job.Log)
	}
}

func TestApplyRequestChecks(t *testing.T) {
	assign := func(target, name, image string) badgekit.Assignment {
		return badgekit.Assignment{Target: target, Name: name, ImageURL: image}
	}
	many := make([]badgekit.Assignment, maxValueImages+1)
	for i := range many {
		many[i] = assign("resolution|2160p", "4K", "https://x/4k.png")
	}
	five := []badgekit.RatingSetting{{ID: "rating_imdb"}, {ID: "rating_tmdb"}, {ID: "rating_rt"}, {ID: "rating_rt_audience"}, {ID: "rating_imdb"}}
	for _, c := range []struct {
		apply badgekit.Apply
		err   string
	}{
		{badgekit.Apply{Assignments: []badgekit.Assignment{assign("nope|x", "X", "https://x/x.png")}}, `unknown Silo badge value "nope|x"`},
		{badgekit.Apply{Assignments: []badgekit.Assignment{assign("resolution|2160p", "4K", "ftp://x/4k.png")}}, `badge "4K" has no image address`},
		{badgekit.Apply{Assignments: many}, "Silo allows at most 32 images per badge; resolution has 33"},
		{badgekit.Apply{BadgeSize: 3}, "the badge size must be between 45% and 200%"},
		{badgekit.Apply{Ratings: five}, "too many rating badges"},
		{badgekit.Apply{Ratings: []badgekit.RatingSetting{{ID: "rating_imdb", Position: "middle"}}}, `IMDb: unknown position "middle"`},
		{badgekit.Apply{Ratings: []badgekit.RatingSetting{{ID: "rating_imdb", Logo: "Tomato"}}}, `IMDb: unknown logo "Tomato"`},
		{badgekit.Apply{Ratings: []badgekit.RatingSetting{{ID: "rating_imdb"}, {ID: "rating_imdb"}}}, `unknown rating badge "rating_imdb"`},
		{badgekit.Apply{Assignments: []badgekit.Assignment{assign("resolution|2160p", "4K", "data:image/png;base64,AA==")}, BadgeSize: 1.2}, ""},
	} {
		req := ApplyRequest{Apply: c.apply}
		if err := req.validate(); ppErr(err) != c.err {
			t.Errorf("validate: %v, want %q", err, c.err)
		}
	}

	// A badge at Silo's limit takes no more images.
	vals := map[string]any{}
	for i := 0; i < maxValueImages; i++ {
		vals[fmt.Sprintf("v%d", i)] = "x.webp"
	}
	stored, _ := json.Marshal(map[string]any{"items": map[string]any{"resolution": map[string]any{"valueImages": vals}}})
	req := ApplyRequest{Apply: badgekit.Apply{Assignments: []badgekit.Assignment{assign("resolution|2160p", "4K", "https://x/4k.png")}}}
	if _, err := mergeDocument(string(stored), req, map[string]string{uploadKey(req.Assignments[0]): "4k.webp"}); ppErr(err) != "resolution would have 33 value images; Silo allows 32" {
		t.Fatalf("full badge: %v", err)
	}
	// An item without a place gets the badge's own; a badge Silo has no
	// label for is named by its id.
	req = ApplyRequest{Apply: badgekit.Apply{Assignments: []badgekit.Assignment{assign("hdr|DV", "DV", "https://x/dv.png")}, Positions: map[string]string{"my_badge": "bottom-right"}}}
	out, err := mergeDocument(`{"items":{"hdr":{"enabled":false},"my_badge":{"enabled":true,"position":"top-left"}}}`, req, map[string]string{uploadKey(req.Assignments[0]): "dv.webp"})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(out.encoded), &doc)
	items := doc["items"].(map[string]any)
	if hdr := items["hdr"].(map[string]any); hdr["position"] != badgekit.DefaultPositions["hdr"] || hdr["enabled"] != false ||
		items["my_badge"].(map[string]any)["position"] != "bottom-right" || !strings.Contains(out.summary, "Moved: my_badge.") || !out.shown["dv.webp"] {
		t.Fatalf("merged: %s\n%s", out.encoded, out.summary)
	}

	// A DV image that failed fails the combined values it would have filled.
	req = ApplyRequest{Apply: badgekit.Apply{FillCombined: true, Assignments: []badgekit.Assignment{assign("hdr|DV", "DV", "https://x/dv.png"), assign("hdr|HDR10", "HDR10", "https://x/hdr10.png")}}}
	failed := failedTargets(req, map[string]string{uploadKey(req.Assignments[1]): "hdr10.webp"})
	if !failed["hdr|DV"] || !failed["hdr|DV HDR10"] || !failed["hdr|DV HLG"] || failed["hdr|HDR10"] {
		t.Fatalf("failed targets: %v", failed)
	}
	if got := sizeLine(ApplyRequest{StyleSize: 1.5}); got != "Badge size: 150%." {
		t.Fatalf("size line: %q", got)
	}

	// Jobs: finished ones are dropped after an hour; running ones count.
	js := newJobStore()
	old := newJob()
	old.end("done", "", nil)
	old.mu.Lock()
	old.Finished = time.Now().Add(-2 * jobRetention)
	old.mu.Unlock()
	js.add(old)
	recent := newJob()
	recent.end("failed", "", errors.New("x"))
	js.add(recent)
	if js.get(old.ID) != nil || js.get(recent.ID) == nil || js.running() {
		t.Fatalf("jobs: old %v, recent %v, running %v", js.get(old.ID), js.get(recent.ID), js.running())
	}
	js.add(newJob())
	if !js.running() {
		t.Fatal("a running job is not seen")
	}
}

func TestUploadOneAndKeptArtwork(t *testing.T) {
	ctx := context.Background()
	silo, faults, srv := ppFakeSilo(t)
	client := ppKeyClient(srv)
	art := testPNG(t, color.RGBA{0, 200, 0, 255})
	// A long name is cut to Silo's 64 characters.
	name := strings.Repeat("Ü", 70)
	ref, err := uploadOne(ctx, client, "", badgekit.Assignment{Name: name, ImageURL: "https://example.com/x.svg", ImageData: art}, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	silo.lock(func() {
		if got := silo.names[ref]; got != "BadgARR "+strings.Repeat("Ü", 56) {
			t.Errorf("uploaded as %q", got)
		}
	})
	text := "data:text/plain;base64," + base64.StdEncoding.EncodeToString([]byte("hello"))
	if _, err := uploadOne(ctx, client, "P", badgekit.Assignment{Name: "Text", ImageURL: text, ImageData: text}, nil, 1); !strings.Contains(ppErr(err), "not an image Silo can use") {
		t.Fatalf("text: %v", err)
	}
	var clear bytes.Buffer
	_ = png.Encode(&clear, image.NewNRGBA(image.Rect(0, 0, 20, 10)))
	empty := "data:image/png;base64," + base64.StdEncoding.EncodeToString(clear.Bytes())
	if _, err := uploadOne(ctx, client, "P", badgekit.Assignment{Name: "Empty", ImageURL: empty, ImageData: empty}, nil, 1); ppErr(err) != "the image is empty" {
		t.Fatalf("empty image: %v", err)
	}

	// The note about kept artwork needs the library and a readable document.
	faults.set("GET /api/v2/settings/overlay-config", 500)
	if note := keptArtworkNote(ctx, client, "", ApplyRequest{StyleSize: 1.5}); note != "" {
		t.Fatalf("without the library: %q", note)
	}
	faults.set("GET /api/v2/settings/overlay-config", 0)
	if note := keptArtworkNote(ctx, client, "{bad", ApplyRequest{StyleSize: 1.5}); note != "" {
		t.Fatalf("unreadable document: %q", note)
	}
}

// ---------------------------------------------------------------- sync

// What the sync shows when the website's answer is not one it can use.
func TestSyncFetchFailures(t *testing.T) {
	ctx := context.Background()
	link := func(base string) string { return base + "/sync/" + badgekit.SyncTokenPrefix + "secret-token" }
	const notBadgarr = "the sync link did not answer like BadgARR; check the link"
	for _, c := range []struct {
		name   string
		paired bool
		reply  ppStep
		want   string
	}{
		{"paired link unknown", true, ppRaw(404, ""), "BadgARR no longer knows this plug-in's link (it was replaced or the server was removed on the website). Unpair, then pair again"},
		{"rate limited", false, ppRaw(429, ""), "BadgARR asked the plug-in to slow down; it tries again later"},
		{"server error", false, ppRaw(500, ""), "BadgARR answered 500"},
		{"not JSON", false, ppRaw(200, "<html>"), notBadgarr},
		{"no format", false, ppAnswer(200, map[string]any{"server": "Den"}), notBadgarr},
		{"newer website", false, ppAnswer(200, map[string]any{"format": badgekit.SyncFormat + 1, "server": "Den"}), "this BadgARR website is newer than the plug-in; update the plug-in in Silo (Admin › Plugins)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			site := ppServe(t, func(w http.ResponseWriter, r *http.Request) { c.reply(w) })
			rt, _ := newTestRuntime(t, "http://127.0.0.1:1")
			if c.paired {
				if err := rt.syncer.SetPaired(ctx, pairedLink{Link: link(site.URL), URL: site.URL}); err != nil {
					t.Fatal(err)
				}
			} else {
				configure(t, rt, "", link(site.URL))
			}
			rt.syncer.SyncOnce(ctx, false)
			if st := rt.syncer.Status(ctx); st.OK || st.Message != c.want || st.Running || st.NextCheck == nil || st.Revision != "" {
				t.Fatalf("status: %+v", st)
			}
		})
	}
	// The website gone: the error does not show the secret link.
	rt, _ := newTestRuntime(t, "http://127.0.0.1:1")
	configure(t, rt, "", link(ppClosedURL()))
	rt.syncer.SyncOnce(ctx, false)
	if st := rt.syncer.Status(ctx); st.OK || !strings.HasPrefix(st.Message, "cannot reach BadgARR: ") || strings.Contains(st.Message, "secret-token") {
		t.Fatalf("unreachable: %+v", st)
	}
}

// A website that answers 200 with the revision already applied changes
// nothing (some proxies drop If-None-Match).
func TestSyncSameRevisionWithout304(t *testing.T) {
	ctx := context.Background()
	silo := newFakeSilo()
	silo.apiKey = "k"
	silo.stored = `{"version":2,"items":{"hdr":{"enabled":true,"position":"top-left"}}}`
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	var fetches, reports atomic.Int32
	site := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/report") {
			reports.Add(1)
			return
		}
		fetches.Add(1)
		ppReply(w, http.StatusOK, map[string]any{"format": 1, "server": "Den", "revision": "r1", "checkSeconds": 30,
			"apply": map[string]any{"packName": " ", "assignments": []any{}, "positions": map[string]string{"hdr": "bottom-right"}}})
	})
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", site.URL+"/sync/"+badgekit.SyncTokenPrefix+"same")
	rt.syncer.SyncOnce(ctx, false)
	// A profile without a name is applied as "BadgARR"; checks are at most
	// once a minute.
	st := rt.syncer.Status(ctx)
	if !st.OK || st.Revision != "r1" || !strings.HasPrefix(st.Message, `Applied "BadgARR".`) || st.Every != 60 {
		t.Fatalf("first sync: %+v", st)
	}
	var stored string
	silo.lock(func() { stored = silo.stored })
	rt.syncer.SyncOnce(ctx, false)
	st = rt.syncer.Status(ctx)
	silo.lock(func() {
		if silo.stored != stored {
			t.Error("the Poster badges were written again")
		}
	})
	if !st.OK || st.Message != "Up to date." || fetches.Load() != 2 || reports.Load() != 1 {
		t.Fatalf("same revision: %+v, %d fetches, %d reports", st, fetches.Load(), reports.Load())
	}
}

// Problems while applying a profile, and what the sync shows for each.
func TestSyncApplyProblems(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T, apply map[string]any) (*runtimeServer, *memStore, *fakeSilo, *ppFaults, *fakeSite) {
		silo, faults, srv := ppFakeSilo(t)
		site := newFakeSite(t)
		site.apply = apply
		rt, store := newTestRuntime(t, srv.URL)
		configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
		return rt, store, silo, faults, site
	}
	failedState := func(rt *runtimeServer) (string, int, time.Time) {
		rt.syncer.mu.Lock()
		defer rt.syncer.mu.Unlock()
		return rt.syncer.st.Failed, rt.syncer.st.Retries, rt.syncer.st.RetryAt
	}

	t.Run("another job running", func(t *testing.T) {
		rt, _, silo, _, _ := setup(t, onePNGProfile(t))
		rt.jobs.add(newJob())
		rt.syncer.SyncOnce(ctx, false)
		st := rt.syncer.Status(ctx)
		if st.OK || st.Message != "Another badge job is running; the plug-in tries again in a minute." || silo.counts().uploads != 0 {
			t.Fatalf("status: %+v", st)
		}
		if failed, _, _ := failedState(rt); failed != "r1" {
			t.Fatalf("failed revision %q", failed)
		}
		// The message promises a retry in a minute: the next check must
		// come then, not after the website's usual interval.
		rt.syncer.mu.Lock()
		next, every := rt.syncer.st.NextCheck, rt.syncer.st.Every
		rt.syncer.mu.Unlock()
		if wait := time.Until(next); wait < 50*time.Second || wait > 70*time.Second {
			t.Fatalf("next check in %v (usual interval %ds), want about a minute", wait.Round(time.Second), every)
		}
	})
	t.Run("no image could be uploaded", func(t *testing.T) {
		rt, _, _, _, site := setup(t, map[string]any{"packName": "Prism", "assignments": []badgekit.Assignment{
			{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: "data:image/png;base64,!!!"},
		}})
		rt.syncer.SyncOnce(ctx, false)
		st := rt.syncer.Status(ctx)
		if st.OK || !strings.HasPrefix(st.Message, "Applying the profile failed: no badge image could be uploaded, so nothing was changed\n"+
			"1 badge image could not be uploaded, so the badge values they were for keep the image they had:\n4K: unreadable inline image") ||
			!strings.HasSuffix(st.Message, "\n"+retryNote) {
			t.Fatalf("status: %q", st.Message)
		}
		if failed, retries, at := failedState(rt); failed != "r1" || retries != 1 || time.Until(at) <= 0 {
			t.Fatalf("retry state: %q %d %v", failed, retries, at)
		}
		if rep := site.lastReport(t); rep.OK || rep.Applied != 0 || rep.Revision != "r1" {
			t.Fatalf("report: %+v", rep)
		}
	})

	kometa := ppServe(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
	oldDir := badgekit.KometaRatingDir
	badgekit.KometaRatingDir = kometa.URL + "/"
	t.Cleanup(func() { badgekit.KometaRatingDir = oldDir })
	t.Run("rating logo missing after the images", func(t *testing.T) {
		apply := onePNGProfile(t)
		apply["ratings"] = []badgekit.RatingSetting{{ID: "rating_imdb", Enabled: true, Logo: "IMDb"}}
		rt, _, silo, _, _ := setup(t, apply)
		rt.syncer.SyncOnce(ctx, false)
		st := rt.syncer.Status(ctx)
		if st.OK || !strings.HasPrefix(st.Message, "The badge images were applied, but saving the rating badges failed: cannot download the IMDb logo from Kometa: ") {
			t.Fatalf("status: %q", st.Message)
		}
		if vi := silo.doc(t)["items"].(map[string]any)["resolution"].(map[string]any)["valueImages"].(map[string]any); vi["2160p"] == nil {
			t.Fatalf("the images were not applied: %v", vi)
		}
	})
	t.Run("rating logo missing", func(t *testing.T) {
		rt, _, _, _, _ := setup(t, map[string]any{"packName": "P", "assignments": []any{},
			"ratings": []badgekit.RatingSetting{{ID: "rating_tmdb", Enabled: true, Logo: "Star"}}})
		rt.syncer.SyncOnce(ctx, false)
		if st := rt.syncer.Status(ctx); st.OK || !strings.HasPrefix(st.Message, "Saving the rating badges failed: cannot download the Star logo from Kometa: ") {
			t.Fatalf("status: %q", st.Message)
		}
	})
	t.Run("old images cannot be cleared", func(t *testing.T) {
		rt, _, silo, faults, site := setup(t, onePNGProfile(t))
		silo.images["pp-unused.webp"], silo.names["pp-unused.webp"] = []byte("x"), "BadgARR Old: 4K"
		site.locked = true
		faults.set("DELETE /api/v2/admin/overlay-images/", 500)
		rt.syncer.SyncOnce(ctx, false)
		st := rt.syncer.Status(ctx)
		if !st.OK || st.Revision != "r1" || strings.Contains(st.Message, "Cleared old images") {
			t.Fatalf("status: %+v", st)
		}
		silo.lock(func() {
			if _, ok := silo.images["pp-unused.webp"]; !ok {
				t.Error("the unused image is gone")
			}
		})
	})
	t.Run("storage refuses the status", func(t *testing.T) {
		rt, store, _, _, _ := setup(t, onePNGProfile(t))
		fs := &writeFailStore{stateStore: store}
		fs.fail.Store(true)
		rt.syncer.store = fs
		rt.syncer.SyncOnce(ctx, false)
		if st := rt.syncer.Status(ctx); !st.OK || st.Revision != "r1" || store.get(syncStateKey) != "" || store.get(scalesKey) != "" {
			t.Fatalf("status %+v, stored %q %q", st, store.get(syncStateKey), store.get(scalesKey))
		}
	})
	t.Run("report not delivered", func(t *testing.T) {
		silo, _, srv := ppFakeSilo(t)
		_ = silo
		site := newFakeSite(t)
		site.apply = map[string]any{"packName": "Prism", "assignments": []any{}, "badgeSize": 1.25}
		web := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/report") {
				ppHangUp(w)
				return
			}
			site.serve(w, r)
		})
		rt, _ := newTestRuntime(t, srv.URL)
		configure(t, rt, "k", web.URL+"/sync/bgr_good")
		rt.syncer.SyncOnce(ctx, false)
		rt.syncer.mu.Lock()
		pending := rt.syncer.st.PendingReport
		rt.syncer.mu.Unlock()
		if st := rt.syncer.Status(ctx); !st.OK || pending == nil || !pending.OK || pending.Revision != "r1" {
			t.Fatalf("status %+v, pending %+v", st, pending)
		}
	})
}

// The paired link and the last sync are read once storage is ready.
func TestSyncerStorageNotReady(t *testing.T) {
	ctx := context.Background()
	rt, store := newTestRuntime(t, "http://127.0.0.1:1")
	rs := &ppReadFailStore{memStore: store}
	rs.setFail("*", true)
	rt.syncer.store = rs
	link := "https://badgarr.example/sync/" + badgekit.SyncTokenPrefix + "saved"
	if err := writeJSON(ctx, store, pairedLinkKey, pairedLink{Link: link, URL: "https://badgarr.example", Server: "Den"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := rt.syncer.link(ctx); l != "" || rt.syncer.Status(ctx).Message != "Not paired with BadgARR yet." {
		t.Fatalf("link while storage is not ready: %q", l)
	}
	rs.setFail("*", false)
	rs.setFail(pairedLinkKey, true)
	if l, _ := rt.syncer.link(ctx); l != "" {
		t.Fatalf("link while it cannot be read: %q", l)
	}
	rs.setFail(pairedLinkKey, false)
	if l, src := rt.syncer.link(ctx); l != link || src != sourcePaired {
		t.Fatalf("link: %q %q", l, src)
	}
	if st := rt.syncer.Status(ctx); !st.Linked || st.Server != "Den" || st.Message != "Not checked yet." {
		t.Fatalf("status: %+v", st)
	}
	if linkID("") != "" || linkID(link) == "" {
		t.Fatal("linkID")
	}
}

// ---------------------------------------------------------------- samples

func TestPosterData(t *testing.T) {
	ctx := context.Background()
	pic := ppPNGBytes(t)
	big := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, badgekit.MaxSamplePoster)...)
	var leaked atomic.Bool
	other := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/p/signed.png":
			_, _ = w.Write(pic)
		case "/p/private.png":
			if r.Header.Get("Authorization") != "Bearer k" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write(pic)
		case "/p/text":
			_, _ = w.Write([]byte("hello"))
		case "/p/big.png":
			_, _ = w.Write(big)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	c := ppKeyClient(srv)
	want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic)
	for _, tc := range []struct{ raw, want, err string }{
		{"/p/signed.png", want, ""},
		{srv.URL + "/p/private.png", want, ""}, // credentials only on Silo's own address
		{"", "", "no picture"},
		{"%zz", "", "invalid URL escape"},
		{"ftp://silo/p.png", "", "not a web address"},
		{"/p/missing.png", "", "the picture answered 404"},
		{"/p/text", "", "the picture is text/plain; charset=utf-8"},
		{"/p/big.png", "", "the picture is too large"},
		{other.URL + "/p.png", "", "the picture answered 401"},
		{ppClosedURL() + "/p.png", "", "connect"},
	} {
		got, err := c.posterData(ctx, tc.raw)
		if got != tc.want || !strings.Contains(ppErr(err), tc.err) || (tc.err != "" && err == nil) {
			t.Errorf("posterData(%q) = %.40q, %v", tc.raw, got, err)
		}
	}
	if leaked.Load() {
		t.Fatal("Silo's credentials went to another host")
	}
}

func TestCatalogFailures(t *testing.T) {
	ctx := context.Background()
	silo, faults, srv := ppFakeSilo(t)
	silo.poster = ppPNGBytes(t)
	client := ppKeyClient(srv)
	faults.set("GET /api/v2/catalog", 500)
	if _, err := CollectSamples(ctx, client); statusOf(err) != 500 {
		t.Fatalf("samples: %v", err)
	}
	if _, err := (&posterPool{}).Random(ctx, client, ""); statusOf(err) != 500 {
		t.Fatalf("poster: %v", err)
	}
	faults.set("GET /api/v2/catalog", 0)

	bare := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		ppReply(w, http.StatusOK, map[string]any{"items": []map[string]any{{"content_id": "movie:x", "type": "movie", "title": "No poster"}}})
	})
	if _, err := (&posterPool{}).Random(ctx, ppKeyClient(bare), ""); ppErr(err) != "Silo has no titles with posters yet" {
		t.Fatalf("no posters: %v", err)
	}

	// A poster Silo no longer sends is not shown.
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", "")
	resp, out := call(t, rt, http.MethodGet, "/api/poster", nil)
	if resp.GetStatusCode() != http.StatusOK {
		t.Fatalf("poster: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	faults.set("GET /posters/", 404)
	img := strings.SplitN(fmt.Sprint(out["image"]), "?", 2)[0]
	if resp, out := call(t, rt, http.MethodGet, "/"+img, nil); resp.GetStatusCode() != http.StatusNotFound || out["error"] != "The picture answered 404." {
		t.Fatalf("poster image: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
}

// Poster samples go only with Silo credentials, and a failure to read or
// send them changes nothing else.
func TestSampleJobFailures(t *testing.T) {
	ctx := context.Background()
	var samplePosts atomic.Int32
	web := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/sync/"):
			ppReply(w, http.StatusOK, map[string]any{"format": 1, "server": "Den", "revision": "n1", "apply": nil})
		case strings.HasSuffix(r.URL.Path, "/samples"):
			samplePosts.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusOK)
		}
	})
	link := web.URL + "/sync/" + badgekit.SyncTokenPrefix + "samples"
	rt, _ := newTestRuntime(t, "http://127.0.0.1:1")
	var collected atomic.Int32
	var items atomic.Value
	items.Store([]badgekit.Sample(nil))
	rt.syncer.collect = func(context.Context, *SiloClient) ([]badgekit.Sample, error) {
		collected.Add(1)
		if got := items.Load().([]badgekit.Sample); got != nil {
			return got, nil
		}
		return nil, errors.New("no catalog")
	}
	idle := func() bool {
		rt.syncer.mu.Lock()
		defer rt.syncer.mu.Unlock()
		return !rt.syncer.sampling
	}
	sent := func() time.Time {
		rt.syncer.mu.Lock()
		defer rt.syncer.mu.Unlock()
		return rt.syncer.st.SamplesSent
	}

	configure(t, rt, "", link)
	rt.syncer.SyncOnce(ctx, true)
	eventually(t, "the sample job", idle)
	if st := rt.syncer.Status(ctx); !st.OK || collected.Load() != 0 || sent().IsZero() {
		t.Fatalf("without Silo: %+v, %d collected", st, collected.Load())
	}

	configure(t, rt, "k", link)
	rt.syncer.SyncOnce(ctx, true)
	eventually(t, "the sample job", idle)
	if collected.Load() != 1 || samplePosts.Load() != 0 {
		t.Fatalf("collect failed: %d collected, %d posts", collected.Load(), samplePosts.Load())
	}

	items.Store([]badgekit.Sample{{Title: "Heat", Kind: "movie"}})
	rt.syncer.SyncOnce(ctx, true)
	eventually(t, "the sample job", idle)
	if collected.Load() != 2 || samplePosts.Load() != 1 || !rt.syncer.Status(ctx).OK {
		t.Fatalf("website refused: %d collected, %d posts", collected.Load(), samplePosts.Load())
	}
	if err := rt.syncer.sendSamples(ctx, ppClosedURL()+"/sync/bgr_x", badgekit.SamplesReport{}); err == nil {
		t.Fatal("samples sent to nobody")
	}
}

// ---------------------------------------------------------------- ratings

func TestSaveRatingsFailures(t *testing.T) {
	ctx := context.Background()
	logo := pngLogo(t)
	kometa := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/IMDb.png":
			_, _ = w.Write(logo)
		case "/Star.png":
			_, _ = w.Write([]byte("not a picture"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	oldDir := badgekit.KometaRatingDir
	badgekit.KometaRatingDir = kometa.URL + "/"
	t.Cleanup(func() { badgekit.KometaRatingDir = oldDir })
	silo, faults, srv := ppFakeSilo(t)
	const before = `{"version":2,"items":{}}`
	silo.stored = before
	client := ppKeyClient(srv)
	imdb := []badgekit.RatingSetting{{ID: "rating_imdb", Enabled: true, Logo: "IMDb"}}
	off := []badgekit.RatingSetting{{ID: "rating_imdb", Enabled: false}}
	for _, c := range []struct {
		name  string
		fault string
		list  []badgekit.RatingSetting
		err   string
		code  int
	}{
		{"logo missing", "", []badgekit.RatingSetting{{ID: "rating_rt", Enabled: true, Logo: "RT-Crit-Fresh"}}, "cannot download the Tomato logo from Kometa: ", 0},
		{"logo not an image", "", []badgekit.RatingSetting{{ID: "rating_imdb", Enabled: true, Logo: "Star"}}, "the Star logo: unreadable image", 0},
		{"upload refused", "POST /api/v2/admin/overlay-images", imdb, "uploading the IMDb logo: ", 500},
		{"settings refused", "GET /api/v2/admin/settings", off, "Silo answered 500", 500},
		{"save refused", "PUT /api/v2/admin/settings/", off, "Silo answered 500", 500},
		{"too many", "", []badgekit.RatingSetting{{ID: "rating_imdb"}, {ID: "rating_tmdb"}, {ID: "rating_rt"}, {ID: "rating_rt_audience"}, {ID: "x"}}, "too many rating badges", 0},
	} {
		if c.fault != "" {
			faults.set(c.fault, 500)
		}
		_, err := SaveRatings(ctx, client, c.list)
		if !strings.Contains(ppErr(err), c.err) || (c.code != 0 && statusOf(err) != c.code) {
			t.Errorf("%s: %v", c.name, err)
		}
		if c.fault != "" {
			faults.set(c.fault, 0)
		}
		silo.lock(func() {
			if silo.stored != before {
				t.Errorf("%s: the Poster badges changed: %s", c.name, silo.stored)
			}
		})
	}
	silo.lock(func() { silo.stored = `{"items":` })
	if _, err := SaveRatings(ctx, client, off); !strings.Contains(ppErr(err), "not valid JSON") {
		t.Fatalf("unreadable document: %v", err)
	}
	if joinList(nil) != "" || joinList([]string{"A", "B", "C"}) != "A, B and C" {
		t.Fatal("joinList")
	}
}

// ---------------------------------------------------------------- images

func TestImageHelperEdges(t *testing.T) {
	for raw, want := range map[string]bool{
		"data:image/svg+xml;base64,PHN2Zy8+": true, "https://x/A.SVG": true, "https://x/a.svg?v=2": true,
		"%zz.svg": false, "https://x/a.png": false,
	} {
		if got := isSVGURL(raw); got != want {
			t.Errorf("isSVGURL(%q) = %v", raw, got)
		}
	}
	pad := bytes.Repeat([]byte(" "), 2000)
	if looksLikeSVG(append(append([]byte{}, pad...), "<svg/>"...)) || !looksLikeSVG(append([]byte("<?xml?><SVG "), pad...)) {
		t.Fatal("looksLikeSVG reads the wrong part")
	}

	huge := "data:image/png;base64," + base64.StdEncoding.EncodeToString(make([]byte, maxImageBytes+1))
	for raw, want := range map[string]string{
		"data:image/png,abc":       "unsupported inline image",
		"no comma":                 "unsupported inline image",
		"data:image/png;base64,!!": "unreadable inline image",
		huge:                       "image is larger than 4 MiB",
	} {
		if _, err := decodeDataURI(raw); !strings.HasPrefix(ppErr(err), want) {
			t.Errorf("decodeDataURI(%.30q): %v", raw, err)
		}
	}

	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil)
	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8 \x00\x00\x00\x00")
	for _, c := range []struct {
		data []byte
		ext  string
		err  string
	}{
		{jpg.Bytes(), ".jpg", ""},
		{webp, ".webp", ""},
		{[]byte("GIF89a\x01\x00\x01\x00garbage"), "", "unreadable GIF image"},
		{[]byte("hello"), "", "not an image Silo can use (text/plain; charset=utf-8)"},
	} {
		out, ext, err := prepareImage(c.data)
		if ext != c.ext || !strings.HasPrefix(ppErr(err), c.err) || (c.err == "" && !bytes.Equal(out, c.data)) {
			t.Errorf("prepareImage(%.10q): %q %v", c.data, ext, err)
		}
	}

	withPrivateImages(t, true)
	srv := pngServer(t)
	if data, err := loadImage(context.Background(), srv.URL+"/4k.png"); err != nil || !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Fatalf("loadImage: %q %v", data, err)
	}
}

func TestNormalizeAndMeasureEdges(t *testing.T) {
	var clear bytes.Buffer
	_ = png.Encode(&clear, image.NewNRGBA(image.Rect(0, 0, 30, 10)))
	if _, err := normalizeBadgeScaled(clear.Bytes(), 1); ppErr(err) != "the image is empty" {
		t.Fatalf("empty image: %v", err)
	}
	if _, err := measureImageScale(clear.Bytes()); ppErr(err) != "the image is empty" {
		t.Fatalf("measure empty image: %v", err)
	}
	if _, err := measureImageScale([]byte("nope")); !strings.HasPrefix(ppErr(err), "unreadable image") {
		t.Fatalf("measure garbage: %v", err)
	}
	if _, err := normalizeBadgeScaled(clear.Bytes(), 0.2); ppErr(err) != "image scale 0.20 is outside 0.40 to 1.00" {
		t.Fatalf("scale: %v", err)
	}
	// Readings beyond the scale limits are held at them.
	paint := func(w, h int, art image.Rectangle) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := art.Min.Y; y < art.Max.Y; y++ {
			for x := art.Min.X; x < art.Max.X; x++ {
				img.Set(x, y, color.NRGBA{255, 255, 255, 255})
			}
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		return buf.Bytes()
	}
	if got, err := measureImageScale(paint(112, 100, image.Rect(6, 0, 106, 100))); err != nil || got != maxImageScale {
		t.Fatalf("artwork over the margin: %v %v", got, err)
	}
	if got, err := measureImageScale(paint(100, 150, image.Rect(6, 74, 94, 76))); err != nil || got != minImageScale {
		t.Fatalf("a sliver: %v %v", got, err)
	}
}

func TestServeAssetTypes(t *testing.T) {
	fsys := fstest.MapFS{
		"ui/assets/guide.pdf": {Data: []byte("%PDF")},
		"ui/assets/blob.qqq":  {Data: []byte("x")},
	}
	for name, want := range map[string]string{"guide.pdf": "application/pdf", "blob.qqq": "application/octet-stream"} {
		if resp := serveAsset(fsys, "ui/assets", name); resp.GetStatusCode() != http.StatusOK || resp.GetHeaders()["Content-Type"] != want {
			t.Errorf("%s: %d %v", name, resp.GetStatusCode(), resp.GetHeaders())
		}
	}
}

// Every rating logo is named once in messages: "IMDb logo", never
// "IMDb logo logo".
func TestLogoLabel(t *testing.T) {
	for in, want := range map[string]string{
		"IMDb logo": "IMDb logo", "TMDB logo": "TMDB logo", "Logo": "Logo",
		"Star": "Star logo", "Tomato with RT": "Tomato with RT logo", "Popcorn": "Popcorn logo",
		"TMDB icon": "TMDB icon", "Icon": "Icon", "Fresh tomato": "Fresh tomato logo", "Silicon": "Silicon logo",
	} {
		if got := logoLabel(in); got != want {
			t.Errorf("logoLabel(%q) = %q, want %q", in, got, want)
		}
	}
	for _, b := range badgekit.RatingBadges {
		for _, l := range b.Logos {
			if got := logoLabel(l.Name); strings.Contains(strings.ToLower(got), "logo logo") {
				t.Errorf("%s: %q", b.ID, got)
			}
		}
	}
}
