package main

import "testing"

// The approval page opens from Silo's admin, so only the website's own
// http(s) pages may be it.
func TestVerifyURLFor(t *testing.T) {
	const base = "https://badgarr.example.com"
	const fallback = base + "/#/pair?code=12345678"
	for _, c := range []struct{ base, raw, want string }{
		{base, "https://badgarr.example.com/#/pair?code=12345678", "https://badgarr.example.com/#/pair?code=12345678"},
		{base, "  https://BadgARR.example.com:443/approve?c=1  ", "https://BadgARR.example.com:443/approve?c=1"},
		{"http://192.168.1.5:8080/badgarr", "http://192.168.1.5:8080/badgarr/#/pair?code=1", "http://192.168.1.5:8080/badgarr/#/pair?code=1"},
		{base, "", fallback},
		{base, "javascript:alert(document.domain)", fallback},
		{base, "JavaScript://badgarr.example.com/%0aalert(1)", fallback},
		{base, "data:text/html,<script>alert(1)</script>", fallback},
		{base, "https://evil.example.net/#/pair?code=12345678", fallback},
		{base, "https://badgarr.example.com.evil.net/", fallback},
		{base, "http://badgarr.example.com/#/pair?code=12345678", fallback},
		{base, "https://badgarr.example.com:8443/#/pair", fallback},
		{base, "https://user@badgarr.example.com/", fallback},
		{base, "//badgarr.example.com/#/pair", fallback},
		{base, "/#/pair?code=12345678", fallback},
	} {
		if got := verifyURLFor(c.base, c.raw, "1234-5678"); got != c.want {
			t.Errorf("verifyURLFor(%q, %q) = %q, want %q", c.base, c.raw, got, c.want)
		}
	}
}
