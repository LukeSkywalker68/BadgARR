package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Fetcher downloads pack files from the web. Unless private fetching is
// allowed it refuses addresses inside private networks, so a public Badgarr
// cannot be used to probe the machines around it.
type Fetcher struct {
	client *http.Client
}

var errPrivate = errors.New("that address is on a private network")

// hostConnections is the most connections to one host. A pack's images all
// come from one: these few are used again and again, instead of a new one
// for every badge of a page.
const hostConnections = 16

func NewFetcher(allowPrivate bool) *Fetcher {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !publicIP(ip) {
				return errPrivate
			}
			return nil
		}
	}
	tr := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          20,
		MaxConnsPerHost:       hostConnections,
		MaxIdleConnsPerHost:   hostConnections,
		IdleConnTimeout:       60 * time.Second,
	}
	return &Fetcher{client: &http.Client{
		Transport: tr,
		Timeout:   45 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
				return errors.New("redirect to a non-web address")
			}
			return nil
		},
	}}
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	// IsPrivate covers 10/8, 172.16/12, 192.168/16 and IPv6 fc00::/7.
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!sharedAddressSpace.Contains(ip)
}

// sharedAddressSpace (100.64.0.0/10) is carrier-grade NAT and Tailscale:
// not the public internet, and not covered by IsPrivate. It is blocked.
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10") // NOSONAR: a range that is blocked, not an address that is used

// Get downloads rawURL, at most limit bytes.
func (f *Fetcher) Get(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	u, err := cleanURL(rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Badgarr (+https://github.com/LukeSkywalker68/BadgARR)")
	resp, err := f.client.Do(req)
	if err != nil {
		if errors.Is(err, errPrivate) {
			return nil, errPrivate
		}
		return nil, fmt.Errorf("could not download %s", hostOf(u))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", hostOf(u), resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("the file is larger than %d MiB", limit>>20)
	}
	return data, nil
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return "the server"
}

// cleanURL checks a pack address and turns a github.com "blob" page link
// into its raw file address, the most common mistake when sharing a pack.
func cleanURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("not a web address: %q", raw)
	}
	if u.Host == "github.com" {
		parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
		if len(parts) >= 5 && parts[2] == "blob" {
			u.Host = "raw.githubusercontent.com"
			u.Path = "/" + strings.Join(append(parts[:2:2], parts[3:]...), "/")
			u.RawQuery = ""
		}
	}
	u.Fragment = ""
	return u.String(), nil
}
