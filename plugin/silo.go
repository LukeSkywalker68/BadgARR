package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const cardOverlaysKey = "defaults.card_overlays"

// SiloClient calls the Silo admin API with an administrator API key.
type SiloClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string {
	body := strings.TrimSpace(e.Body)
	if len(body) > 300 {
		body = body[:300] + "…"
	}
	return fmt.Sprintf("Silo answered %d: %s", e.Status, body)
}

// maxAttempts bounds retries of a request Silo rate-limited (429).
const maxAttempts = 8

func (c *SiloClient) do(ctx context.Context, method, path string, body []byte, contentType string, headers map[string]string) (*http.Response, []byte, error) {
	if c.APIKey == "" {
		return nil, nil, errors.New("no Silo API key is configured: add one in the plugin's settings")
	}
	for attempt := 1; ; attempt++ {
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, reader)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Accept", "application/json")
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot reach Silo at %s: %w", c.BaseURL, err)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return resp, nil, err
		}
		if resp.StatusCode != http.StatusTooManyRequests || attempt >= maxAttempts {
			return resp, data, nil
		}
		// Silo rate-limits bursts: wait as long as it asks, then retry.
		select {
		case <-time.After(retryAfter(resp.Header.Get("Retry-After"), attempt)):
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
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
		return errors.New("the settings changed while importing; run Apply again")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &apiError{resp.StatusCode, string(data)}
	}
	return nil
}

// fetchClient downloads packs and images from the public internet.
var fetchClient = &http.Client{Timeout: 30 * time.Second}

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
	req.Header.Set("User-Agent", "silo-plugin-nuvio-badges")
	resp, err := fetchClient.Do(req)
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
// file address, the most common mistake when sharing a pack.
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
