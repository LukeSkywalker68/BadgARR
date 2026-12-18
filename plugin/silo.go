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
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

const cardOverlaysKey = "defaults.card_overlays"

// userAgent names the plug-in in every request it sends.
var userAgent = func() string {
	v := strings.TrimPrefix(version, "v")
	if v == "" {
		var m struct {
			Version string `json:"version"`
		}
		_ = json.Unmarshal(manifestJSON, &m)
		v = m.Version
	}
	return "silo-plugin-badgarr/" + v
}()

// Credentials give the Silo client its bearer token: a Silo API key from the
// settings (APIKey) or the plug-in's own sign-in to Silo (siloAuth).
type Credentials interface {
	// Method is "apikey" or "session", as Status reports it.
	Method() string
	// Token returns the bearer token and the profile to act as ("" for
	// none), renewing a token that is about to expire.
	Token(ctx context.Context, c *SiloClient) (token, profile string, err error)
	// Unauthorized is told that Silo answered 401 to token. retry says a new
	// token is ready; an error replaces Silo's answer.
	Unauthorized(ctx context.Context, c *SiloClient, token string) (retry bool, err error)
	// Forbidden is told that Silo answered 403 to a request acting as
	// profile. It returns the profile to try again as, or "" to give up; an
	// error replaces Silo's answer.
	Forbidden(ctx context.Context, c *SiloClient, profile string) (string, error)
}

// APIKey is an administrator API key from the plug-in's settings.
type APIKey string

func (APIKey) Method() string { return "apikey" }

func (k APIKey) Token(context.Context, *SiloClient) (string, string, error) {
	return string(k), "", nil
}

func (APIKey) Unauthorized(context.Context, *SiloClient, string) (bool, error) { return false, nil }

func (APIKey) Forbidden(context.Context, *SiloClient, string) (string, error) { return "", nil }

// SiloClient calls the Silo admin API.
type SiloClient struct {
	BaseURL string
	Creds   Credentials // nil: not connected
	HTTP    *http.Client
}

// errNotConnected is what every Silo call answers while the plug-in has no
// way to sign in.
var errNotConnected = errors.New("the plug-in is not connected to Silo: press Connect to Silo on the plug-in page, or set a Silo API key in its settings")

// HasCredentials says whether the client can call Silo's admin API.
func (c *SiloClient) HasCredentials() bool { return c != nil && c.Creds != nil }

// Method is "apikey", "session" or "" (not connected).
func (c *SiloClient) Method() string {
	if !c.HasCredentials() {
		return ""
	}
	return c.Creds.Method()
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("Silo answered %d: %s", e.Status, problemText(e.Body))
}

// problemText reads the human part of an error body (problem JSON's detail
// or title, or an "error"/"message" field), else the body itself, cut short.
func problemText(body string) string {
	var p map[string]any
	if json.Unmarshal([]byte(body), &p) == nil {
		for _, k := range []string{"detail", "error", "message", "title"} {
			if s, ok := p[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	body = strings.TrimSpace(body)
	if r := []rune(body); len(r) > 300 {
		body = string(r[:300]) + "…"
	}
	if body == "" {
		body = "(no details)"
	}
	return body
}

// statusOf returns the HTTP status of an apiError, or 0.
func statusOf(err error) int {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 0
}

// maxAttempts bounds retries of a request Silo rate-limited (429).
const maxAttempts = 8

func (c *SiloClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *SiloClient) do(ctx context.Context, method, path string, body []byte, contentType string, headers map[string]string) (*http.Response, []byte, error) {
	return c.send(ctx, method, path, body, contentType, headers, true)
}

// actingProfiles remembers, per token, the profile requests act as when
// the credentials name none (an API key): Silo refuses a request about what
// a viewer sees, such as its catalog, that names no profile (422 "The
// X-Profile-Id header is required").
var actingProfiles sync.Map // tokenKey(token) -> profile id

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

// needsProfile says whether Silo refused a request for naming no profile.
func needsProfile(resp *http.Response, data []byte) bool {
	return (resp.StatusCode == http.StatusUnprocessableEntity || resp.StatusCode == http.StatusBadRequest) &&
		bytes.Contains(data, []byte("X-Profile-Id"))
}

// viewerProfile is the profile to act as for credentials that name none:
// the primary one, unless a PIN locks it, else the first without a PIN,
// else the primary one anyway ("" when the account has none).
func (c *SiloClient) viewerProfile(ctx context.Context) (string, error) {
	list, err := c.Profiles(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range list {
		if p.IsPrimary && !p.HasPIN && p.ID != "" {
			return string(p.ID), nil
		}
	}
	for _, p := range list {
		if !p.HasPIN && p.ID != "" {
			return string(p.ID), nil
		}
	}
	for _, p := range list {
		if p.IsPrimary {
			return string(p.ID), nil
		}
	}
	return "", nil
}

// send calls Silo with the client's credentials. actAs sends the profile the
// credentials act as and, after a 403, retries once as the account's primary
// profile; without it the request names no profile. Credentials that act as
// no profile (an API key) take one when Silo asks for it (viewerProfile).
func (c *SiloClient) send(ctx context.Context, method, path string, body []byte, contentType string, headers map[string]string, actAs bool) (*http.Response, []byte, error) {
	if !c.HasCredentials() {
		return nil, nil, errNotConnected
	}
	token, profile, err := c.Creds.Token(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	if !actAs {
		profile = ""
	} else if profile == "" {
		if v, ok := actingProfiles.Load(tokenKey(token)); ok {
			profile = v.(string)
		}
	}
	refreshed, reprofiled := false, false
	for attempt := 1; ; attempt++ {
		h := map[string]string{"Authorization": "Bearer " + token}
		if profile != "" {
			h["X-Profile-Id"] = profile
		}
		if contentType != "" {
			h["Content-Type"] = contentType
		}
		for k, v := range headers {
			h[k] = v
		}
		resp, data, err := c.raw(ctx, method, path, body, h)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case resp.StatusCode == http.StatusUnauthorized && !refreshed:
			refreshed = true
			retry, err := c.Creds.Unauthorized(ctx, c, token)
			if err != nil {
				return nil, nil, err
			}
			if retry {
				if token, profile, err = c.Creds.Token(ctx, c); err != nil {
					return nil, nil, err
				}
				if !actAs {
					profile = ""
				}
				continue
			}
		case actAs && profile == "" && !reprofiled && needsProfile(resp, data):
			reprofiled = true
			if next, err := c.viewerProfile(ctx); err == nil && next != "" {
				actingProfiles.Store(tokenKey(token), next)
				profile = next
				continue
			}
		case resp.StatusCode == http.StatusForbidden && actAs && !reprofiled:
			reprofiled = true
			next, err := c.Creds.Forbidden(ctx, c, profile)
			if err != nil {
				return nil, nil, err
			}
			if next != "" && next != profile {
				profile = next
				continue
			}
		case resp.StatusCode == http.StatusTooManyRequests && attempt < maxAttempts:
			// Silo rate-limits bursts: wait as long as it asks, then retry.
			select {
			case <-time.After(retryAfter(resp.Header.Get("Retry-After"), attempt)):
				continue
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		return resp, data, nil
	}
}

// raw sends one request with exactly the given headers (plus Accept and
// User-Agent) and reads the answer.
func (c *SiloClient) raw(ctx context.Context, method, path string, body []byte, headers map[string]string) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, reader)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("Silo at %s did not answer in time", c.BaseURL)
		}
		return nil, nil, fmt.Errorf("cannot reach Silo at %s: %w", c.BaseURL, netErr(err))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	if err != nil {
		return resp, nil, err
	}
	return resp, data, nil
}

// public posts JSON to one of Silo's public routes (sign-in), without
// credentials.
func (c *SiloClient) public(ctx context.Context, path string, body any) (*http.Response, []byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	return c.raw(ctx, http.MethodPost, path, data, map[string]string{"Content-Type": "application/json"})
}

// netErr drops the request line from a transport error ("Get \"…\": "),
// which repeats the address and could show a secret sync link.
func netErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// retryAfter reads a Retry-After header (seconds or an HTTP date), falling
// back to a growing delay, and caps the wait at a minute.
func retryAfter(header string, attempt int) time.Duration {
	wait := time.Duration(attempt) * 2 * time.Second
	if secs, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && secs >= 0 {
		wait = time.Duration(secs)*time.Second + 250*time.Millisecond
	} else if when, err := http.ParseTime(header); err == nil {
		wait = time.Until(when) + 250*time.Millisecond
	}
	if wait < 500*time.Millisecond {
		wait = 500 * time.Millisecond
	}
	if wait > time.Minute {
		wait = time.Minute
	}
	return wait
}

// siloProfile is one profile of the signed-in account.
type siloProfile struct {
	ID        flexID `json:"id"`
	Name      string `json:"name"`
	HasPIN    bool   `json:"has_pin"`
	IsPrimary bool   `json:"is_primary"`
}

// flexID reads an id sent as a string or a number.
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = flexID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexID(n.String())
	return nil
}

// Profiles lists the account's profiles (GET /api/v2/profiles), sent
// without a profile.
func (c *SiloClient) Profiles(ctx context.Context) ([]siloProfile, error) {
	resp, data, err := c.send(ctx, http.MethodGet, "/api/v2/profiles", nil, "", nil, false)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{resp.StatusCode, string(data)}
	}
	var list []siloProfile
	if err := json.Unmarshal(data, &list); err == nil {
		return list, nil
	}
	var wrapped struct {
		Items    []siloProfile `json:"items"`
		Profiles []siloProfile `json:"profiles"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return nil, fmt.Errorf("reading Silo's profiles: %w", err)
	}
	if len(wrapped.Items) > 0 {
		return wrapped.Items, nil
	}
	return wrapped.Profiles, nil
}

// OverlayImage is one entry of Silo's badge image library.
type OverlayImage struct {
	Ref  string `json:"ref"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type overlayConfig struct {
	Defaults              *string        `json:"defaults"`
	Images                []OverlayImage `json:"images"`
	ImageUploadsAvailable bool           `json:"image_uploads_available"`
}

// OverlayConfig reads GET /api/v2/settings/overlay-config.
func (c *SiloClient) OverlayConfig(ctx context.Context) (*overlayConfig, error) {
	resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/settings/overlay-config", nil, "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{resp.StatusCode, string(data)}
	}
	var cfg overlayConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("reading overlay config: %w", err)
	}
	return &cfg, nil
}

// UploadImage posts image bytes to the badge image library. Silo stores
// images by content hash, so uploading the same image again returns the
// existing ref.
func (c *SiloClient) UploadImage(ctx context.Context, name, filename, mediaType string, image []byte) (string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("name", name); err != nil {
		return "", err
	}
	// Silo checks the part's own Content-Type (image/png, image/jpeg or
	// image/webp); CreateFormFile would send application/octet-stream.
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
	partHeader.Set("Content-Type", mediaType)
	part, err := w.CreatePart(partHeader)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(image); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	resp, data, err := c.do(ctx, http.MethodPost, "/api/v2/admin/overlay-images", buf.Bytes(), w.FormDataContentType(), nil)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", &apiError{resp.StatusCode, string(data)}
	}
	var img OverlayImage
	if err := json.Unmarshal(data, &img); err != nil || img.Ref == "" {
		// Some API shapes wrap the image.
		var wrapped struct {
			Image OverlayImage `json:"image"`
		}
		if json.Unmarshal(data, &wrapped) == nil && wrapped.Image.Ref != "" {
			return wrapped.Image.Ref, nil
		}
		return "", fmt.Errorf("upload answered without an image ref")
	}
	return img.Ref, nil
}

// StoredCardOverlays returns the stored server-wide Poster badges document
// (empty when none is stored) and the settings ETag that a write must send.
func (c *SiloClient) StoredCardOverlays(ctx context.Context) (string, string, error) {
	resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/admin/settings", nil, "", nil)
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", &apiError{resp.StatusCode, string(data)}
	}
	etag := resp.Header.Get("ETag")
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", "", fmt.Errorf("reading admin settings: %w", err)
	}
	// The stored settings are a string dictionary, either at the top level
	// or under "values"/"settings".
	values := map[string]string{}
	for _, wrapper := range []string{"values", "settings"} {
		if raw, ok := payload[wrapper]; ok {
			_ = json.Unmarshal(raw, &values)
		}
	}
	if len(values) == 0 {
		for k, raw := range payload {
			var s string
			if json.Unmarshal(raw, &s) == nil {
				values[k] = s
			}
		}
	}
	return values[cardOverlaysKey], etag, nil
}

// SaveCardOverlays writes the server-wide Poster badges document.
func (c *SiloClient) SaveCardOverlays(ctx context.Context, document, etag string) error {
	body, _ := json.Marshal(map[string]string{"value": document})
	headers := map[string]string{}
	if etag != "" {
		headers["If-Match"] = etag
	}
	resp, data, err := c.do(ctx, http.MethodPut, "/api/v2/admin/settings/"+url.PathEscape(cardOverlaysKey), body, "application/json", headers)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusPreconditionFailed {
		return errors.New("Silo's Poster badges changed while the plug-in was saving them; it tries again at the next sync")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &apiError{resp.StatusCode, string(data)}
	}
	return nil
}

// allowPrivateImages is the "allow_private_images" setting: badge images
// may come from private network addresses, for packs hosted at home.
var allowPrivateImages atomic.Bool

// setAllowPrivateImages applies the setting; connections opened under the
// old one are dropped.
func setAllowPrivateImages(on bool) {
	if allowPrivateImages.Swap(on) != on {
		fetchClient.CloseIdleConnections()
	}
}

var errPrivateAddress = errors.New(`that address is on a private network; turn on "Allow badge images from private addresses" in the plug-in's settings to use it`)

// fetchClient downloads badge images, whose addresses come from a BadgARR
// profile. Like the website's Fetcher (fetch.go, NewFetcher), it refuses to
// connect to private, loopback, link-local, multicast and unspecified
// addresses unless allowPrivateImages is on. The check runs when dialing,
// on the address DNS gave, so it covers every redirect too.
var fetchClient = newFetchClient(fetchDialControl)

// logoClient downloads the rating logos from Kometa's and Silo Rating Icons'
// fixed addresses (badgekit.KometaRatingDir, badgekit.RatingIconsDir), which
// no profile chooses.
var logoClient = newFetchClient(nil)

func newFetchClient(control func(network, address string, c syscall.RawConn) error) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: control}
	tr := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
				return errors.New("redirect to a non-web address")
			}
			return nil
		},
	}
}

func fetchDialControl(_, address string, _ syscall.RawConn) error {
	if allowPrivateImages.Load() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !publicIP(ip) {
		return errPrivateAddress
	}
	return nil
}

// publicIP is a copy of the website's publicIP (fetch.go): keep them alike.
func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	// IsPrivate covers 10/8, 172.16/12, 192.168/16 and IPv6 fc00::/7.
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!sharedAddressSpace.Contains(ip)
}

// sharedAddressSpace (100.64.0.0/10) is carrier-grade NAT and Tailscale:
// not the public internet, and not covered by IsPrivate. It is blocked.
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10") // NOSONAR: a range that is blocked, not an address that is used

// fetchURL downloads rawURL, refusing bodies larger than limit.
func fetchURL(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("not a web address: %q", rawURL)
	}
	u = rewriteGitHubBlob(u)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	client := fetchClient
	if strings.HasPrefix(rawURL, badgekit.KometaRatingDir) || strings.HasPrefix(rawURL, badgekit.RatingIconsDir) {
		client = logoClient
	}
	resp, err := client.Do(req)
	if errors.Is(err, errPrivateAddress) {
		return nil, fmt.Errorf("%s: %w", u.Hostname(), errPrivateAddress)
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", u.Host, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file is larger than %d MiB", limit>>20)
	}
	return data, nil
}

// rewriteGitHubBlob turns a github.com/.../blob/... page link into its raw
// file address, the most common mistake when sharing a badge image.
func rewriteGitHubBlob(u *url.URL) *url.URL {
	if u.Host != "github.com" {
		return u
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(parts) >= 5 && parts[2] == "blob" {
		raw := *u
		raw.Host = "raw.githubusercontent.com"
		raw.Path = "/" + strings.Join(append(parts[:2], parts[3:]...), "/")
		raw.RawQuery = ""
		return &raw
	}
	return u
}
