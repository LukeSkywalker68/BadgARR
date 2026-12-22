package main

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// base is the address that links in an answer start with, such as
// http://192.168.1.10:7979. If an address is set (Settings › Connections
// or BADGARR_BASE_URL), base is that address. If not, base is the address the browser or plug-in used to
// reach Badgarr, so nobody has to type in an IP address and port.
//
// A proxy in front of Badgarr can say which address people opened, with
// X-Forwarded-Proto and X-Forwarded-Host. A proxy counts only if it
// connects from loopback, from a private address, or from an address in
// BADGARR_TRUSTED_PROXIES. Only the one who asked sees what these headers
// give: nothing worked out here is stored or sent to anyone else (sign-in
// emails name only a set address).
func (a *App) base(r *http.Request) string {
	if u := a.conf().BaseURL; u != nil {
		return u.String()
	}
	scheme, host := "http", r.Host
	if r.TLS != nil {
		scheme = "https"
	}
	if a.trustedProxy(peerIP(r)) {
		if p := strings.ToLower(firstValue(r.Header.Get("X-Forwarded-Proto"))); p == "http" || p == "https" {
			scheme = p
		}
		if h := firstValue(r.Header.Get("X-Forwarded-Host")); validHost(h) {
			host = h
		}
	}
	if !validHost(host) {
		host = "localhost" + listenPort(a.cfg.Listen)
	}
	return scheme + "://" + host
}

// link is base plus a path, for example "/sync/…".
func (a *App) link(r *http.Request, path string) string { return a.base(r) + path }

// secure reports whether people reach Badgarr over HTTPS. Cookies are then
// sent only over HTTPS.
func (a *App) secure(r *http.Request) bool { return strings.HasPrefix(a.base(r), "https://") }

// peerIP is the address of the machine at the other end of the connection:
// the caller, or the proxy in front of Badgarr.
func peerIP(r *http.Request) string {
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return ap.Addr().Unmap().String()
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// firstValue is the first entry of a header that proxies may make into a
// list ("https, http"). The first entry is what the visitor used.
func firstValue(s string) string {
	s, _, _ = strings.Cut(s, ",")
	return strings.TrimSpace(s)
}

// validHost accepts a host as it is written in a Host header: a name or an
// IP address, with an optional port ("badges.example.com",
// "192.168.1.10:7979", "[fd00::1]:7979"). It rejects anything else, so a
// made-up header cannot add a path, a user name or a second address to a
// link.
func validHost(h string) bool {
	if h == "" || len(h) > 260 {
		return false
	}
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(".-_:[]", c)) {
			return false
		}
	}
	u, err := url.Parse("//" + h) // only the host part is parsed
	return err == nil && u.Host == h && u.Hostname() != ""
}

// listenPort is ":7979" for BADGARR_LISTEN ":7979", used when a request
// names no host at all.
func listenPort(listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil && port != "" {
		return ":" + port
	}
	return ""
}
